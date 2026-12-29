package estuarytest

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/estuary/terraform-provider-estuary/internal/catalog"
	"github.com/estuary/terraform-provider-estuary/internal/utils"
)

// encryptionPath is the path of the config encryption service.
const encryptionPath string = "/v1/encrypt-config"

// outageMessage is the error of a request Estuary's database is too busy to answer, sent with status 200.
const outageMessage string = "pool timed out while waiting for an open connection"

// Statuses of the finished jobs.
const (
	publicationSuccess string = "success"
	conflictStatus     string = "expectPubIdMismatch"
	discoverSuccess    string = "SUCCESS"
)

// declaredVariable matches a variable declaration of an operation.
var declaredVariable *regexp.Regexp = regexp.MustCompile(`\$(\w+):`)

// graphqlRequest is a GraphQL request naming the operation to run.
type graphqlRequest struct {
	Query         string         `json:"query"`
	OperationName string         `json:"operationName"`
	Variables     map[string]any `json:"variables"`
}

// page is the page information of a connection.
type page struct {
	HasNextPage bool    `json:"hasNextPage"`
	EndCursor   *string `json:"endCursor"`
}

// finishPublication returns the next status of the publication id, publishing its draft on success.
func (estuary *Estuary) finishPublication(id string) (string, []DraftError) {
	var status string = publicationSuccess
	var finished publication = estuary.publications[id]

	if len(estuary.PublicationStatus) > 0 {
		status = estuary.PublicationStatus[0]
	}

	if len(estuary.PublicationStatus) > 1 {
		estuary.PublicationStatus = estuary.PublicationStatus[1:]
	}

	if status != publicationSuccess {
		return status, estuary.DraftErrors
	}

	if finished.dryRun {
		estuary.drafts[finished.draftID] = estuary.validate(estuary.drafts[finished.draftID])

		return status, nil
	}

	if conflicts := estuary.publish(estuary.drafts[finished.draftID], finished.dataPlane); len(conflicts) > 0 {
		return conflictStatus, conflicts
	}

	return status, nil
}

func (estuary *Estuary) draftPage(draftID string, continued bool) map[string]any {
	var specs []DraftSpec = estuary.drafts[draftID]
	var edges []any = []any{}
	var info page
	var next string = "1"

	if !continued && len(specs) > 1 {
		specs = specs[:1]
		info = page{HasNextPage: true, EndCursor: &next}
	} else if continued {
		specs = specs[1:]
	}

	for _, spec := range specs {
		edges = append(edges, map[string]any{"node": spec})
	}

	return map[string]any{"edges": edges, "pageInfo": info}
}

func (estuary *Estuary) answer(request graphqlRequest) any {
	draftID, _ := request.Variables["draftId"].(string)
	dataPlane, _ := request.Variables["dataPlane"].(string)
	jobID, _ := request.Variables["id"].(string)

	switch request.OperationName {
	case "LiveSpecs":
		var edges []any = []any{}

		for _, name := range request.Variables["names"].([]any) {
			var node map[string]any = map[string]any{"catalogName": name, "liveSpec": nil}

			if live, found := estuary.Live[name.(string)]; found {
				node["liveSpec"] = live
			}

			edges = append(edges, map[string]any{"node": node})
		}

		return map[string]any{"liveSpecs": map[string]any{"edges": edges, "pageInfo": page{}}}
	case "ConnectorSpec":
		var image string = request.Variables["image"].(string)

		if strings.Contains(image, "unknown") {
			return map[string]any{"connectorSpec": nil}
		}

		return map[string]any{"connectorSpec": map[string]any{
			"imageTag":           cmp.Or(estuary.DefaultImageTag, image[strings.LastIndex(image, ":"):]),
			"endpointSpecSchema": map[string]any{"type": "object"},
		}}
	case "CreateDraft":
		estuary.created++

		draftID = fmt.Sprintf("draft-%d", estuary.created)

		return map[string]any{"createDraft": map[string]any{"id": draftID}}
	case "StageDraftSpecs":
		content, _ := json.Marshal(request.Variables["specs"])

		var specs []DraftSpec

		_ = json.Unmarshal(content, &specs)

		estuary.Staged = append(estuary.Staged, specs...)
		estuary.drafts[draftID] = append(estuary.drafts[draftID], specs...)

		return map[string]any{"stageDraftSpecs": []any{}}
	case "CreateDiscover":
		estuary.drafts[draftID] = estuary.discover(estuary.drafts[draftID])

		return map[string]any{"createDiscover": map[string]any{"id": "discover"}}
	case "Discover":
		var status string = discoverSuccess

		if estuary.DiscoverStatus != "" {
			status = estuary.DiscoverStatus
		}

		return map[string]any{"discover": map[string]any{"status": status, "errors": estuary.DraftErrors}}
	case "DraftSpecs":
		return map[string]any{"draft": map[string]any{"specs": estuary.draftPage(draftID, request.Variables["after"] != nil)}}
	case "CreatePublication":
		dryRun, _ := request.Variables["dryRun"].(bool)

		jobID = fmt.Sprintf("publication-%d", len(estuary.Operations))

		estuary.publications[jobID] = publication{draftID: draftID, dataPlane: dataPlane, dryRun: dryRun}

		return map[string]any{"createPublication": map[string]any{"id": jobID}}
	case "Publication":
		status, errors := estuary.finishPublication(jobID)

		var lockFailures []any = []any{}

		for _, name := range estuary.LockFailures {
			lockFailures = append(lockFailures, map[string]any{"catalogName": name})
		}

		return map[string]any{"publication": map[string]any{"status": map[string]any{"type": status, "lockFailures": lockFailures}, "errors": errors}}
	case "DeleteDraft":
		delete(estuary.drafts, draftID)

		return map[string]any{"deleteDraft": draftID}
	}

	return nil
}

func (estuary *Estuary) serveEncryption(writer http.ResponseWriter, received *http.Request, body []byte) {
	estuary.Encrypted = append(estuary.Encrypted, string(body))

	if received.Header.Get("Authorization") != "" {
		estuary.violations = append(estuary.violations, "the encryption service received the token")
	}

	if estuary.EncryptionStatus != 0 {
		writer.WriteHeader(estuary.EncryptionStatus)
	}

	if estuary.EncryptionReply != "" {
		_, _ = io.WriteString(writer, estuary.EncryptionReply)

		return
	}

	request, _ := decodeModel(body)

	var config map[string]any = utils.Lookup(request, catalog.ConfigKey)

	estuary.encrypt(config)

	_ = json.NewEncoder(writer).Encode(config)
}

// declaresVariables reports whether the operation declares exactly the variables sent.
func (request graphqlRequest) declaresVariables() bool {
	var declared []string

	for _, match := range declaredVariable.FindAllStringSubmatch(request.Query, -1) {
		declared = append(declared, match[1])
	}

	slices.Sort(declared)

	return slices.Equal(declared, slices.Sorted(maps.Keys(request.Variables)))
}

func (estuary *Estuary) serveGraphql(writer http.ResponseWriter, received *http.Request, body []byte) {
	var request graphqlRequest

	_ = json.Unmarshal(body, &request)

	if received.Header.Get("Authorization") != "Bearer "+Token {
		estuary.violations = append(estuary.violations, request.OperationName+" was sent without the token")
	}

	if !strings.Contains(request.Query, " "+request.OperationName) {
		estuary.violations = append(estuary.violations, request.OperationName+" doesn't name its query")
	}

	if !request.declaresVariables() {
		estuary.violations = append(estuary.violations, fmt.Sprintf("%s was sent the variables %v, not the ones it declares", request.OperationName, request.Variables))
	}

	estuary.Operations = append(estuary.Operations, request.OperationName)
	estuary.Variables[request.OperationName] = request.Variables

	if message := estuary.OperationErrors[request.OperationName]; message != "" {
		_ = json.NewEncoder(writer).Encode(map[string]any{"data": nil, "errors": []any{map[string]any{"message": message, "path": []any{request.OperationName}, "extensions": map[string]any{"code": "FORBIDDEN"}}}})

		return
	}

	if reply, found := estuary.OperationReplies[request.OperationName]; found {
		writer.WriteHeader(reply.Status)

		_, _ = io.WriteString(writer, reply.Body)

		return
	}

	if estuary.OperationOutages[request.OperationName] > 0 {
		estuary.OperationOutages[request.OperationName]--

		_ = json.NewEncoder(writer).Encode(map[string]any{"data": nil, "errors": []any{map[string]any{"message": outageMessage, "path": []any{request.OperationName}}}})

		return
	}

	_ = json.NewEncoder(writer).Encode(map[string]any{"data": estuary.answer(request)})
}
