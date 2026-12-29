package graphql

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/estuary/terraform-provider-estuary/internal/commons/httpclient"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

//go:embed operations/*.graphql
var operationFiles embed.FS

// operation is a GraphQL operation, defined in the operations file of its name.
type operation struct {
	name       string
	idempotent bool
}

type operationRequest struct {
	Query         string         `json:"query"`
	OperationName string         `json:"operationName"`
	Variables     map[string]any `json:"variables"`
}

type operationError struct {
	Message    string `json:"message"`
	Path       []any  `json:"path"`
	Extensions struct {
		Code string `json:"code"`
	} `json:"extensions"`
}

type operationResponse[Data any] struct {
	Data   *Data            `json:"data"`
	Errors []operationError `json:"errors"`
}

// operationFailure is the failure of an operation the API answered with errors.
type operationFailure struct {
	error
	transient bool
}

type pageInfo struct {
	HasNextPage bool    `json:"hasNextPage"`
	EndCursor   *string `json:"endCursor"`
}

// createdJob is what the mutations creating a draft, a publication or a discover return.
type createdJob struct {
	ID string `json:"id"`
}

var (
	liveSpecsOperation         operation = operation{name: "LiveSpecs", idempotent: true}
	connectorSpecOperation     operation = operation{name: "ConnectorSpec", idempotent: true}
	createDraftOperation       operation = operation{name: "CreateDraft"}
	stageDraftSpecsOperation   operation = operation{name: "StageDraftSpecs", idempotent: true}
	draftSpecsOperation        operation = operation{name: "DraftSpecs", idempotent: true}
	deleteDraftOperation       operation = operation{name: "DeleteDraft", idempotent: true}
	createPublicationOperation operation = operation{name: "CreatePublication"}
	publicationOperation       operation = operation{name: "Publication", idempotent: true}
	createDiscoverOperation    operation = operation{name: "CreateDiscover"}
	discoverOperation          operation = operation{name: "Discover", idempotent: true}
)

const (
	apiPath            string = "/api/graphql"
	operationDirectory string = "operations/"
	operationExtension string = ".graphql"
)

// execute runs operation with variables and returns its data, failing on any GraphQL error.
func execute[Data any](ctx context.Context, client *Client, operation operation, variables map[string]any) (Data, error) {
	var data Data
	var received operationResponse[Data]

	query, err := operationFiles.ReadFile(operationDirectory + operation.name + operationExtension)

	if err != nil {
		return data, fmt.Errorf("reading the operation %s: %w", operation.name, err)
	}

	tflog.Debug(ctx, "Executing GraphQL operation", map[string]any{"operation": operation.name})

	responseBody, err := client.api.Post(ctx, httpclient.Request{
		Path: apiPath,
		Body: operationRequest{
			Query:         string(query),
			OperationName: operation.name,
			Variables:     variables,
		},
		Idempotent:  operation.idempotent,
		FailedReply: isOutage,
	})

	if err != nil {
		return data, fmt.Errorf("%s: %w", operation.name, client.withResponseBody(ctx, err))
	}

	if err := json.Unmarshal(responseBody, &received); err != nil {
		return data, fmt.Errorf("%s: %w: decoding it: %w", operation.name, httpclient.ErrUnusableReply, err)
	}

	if len(received.Errors) > 0 {
		return data, operationFailure{
			error:     fmt.Errorf("%s: %s", operation.name, client.masked(ctx, joinErrors(received.Errors))),
			transient: areTransient(received.Errors),
		}
	}

	if received.Data == nil {
		return data, fmt.Errorf("%s: %w: it has no data", operation.name, httpclient.ErrUnusableReply)
	}

	return *received.Data, nil
}

// paginate calls readPage with the cursor of each page until the last one.
func paginate(readPage func(cursor *string) (pageInfo, error)) error {
	var cursor *string

	for {
		page, err := readPage(cursor)

		if err != nil || !page.HasNextPage {
			return err
		}

		if page.EndCursor == nil {
			return errors.New("the page has no end cursor")
		}

		cursor = page.EndCursor
	}
}

// areTransient reports whether operationErrors all come from running the operation, which gives them a path, and lack
// the code of a denial, as when Estuary's database is too busy.
func areTransient(operationErrors []operationError) bool {
	return !slices.ContainsFunc(operationErrors, func(operationError operationError) bool {
		return operationError.Extensions.Code != "" || len(operationError.Path) == 0
	})
}

// isOutage reports whether a response body only has transient errors.
func isOutage(responseBody []byte) bool {
	var received operationResponse[json.RawMessage]

	return json.Unmarshal(responseBody, &received) == nil && len(received.Errors) > 0 && areTransient(received.Errors)
}

// isPermanent reports whether the operation that failed with err would fail the same way if executed again.
func isPermanent(err error) bool {
	var failure operationFailure

	if errors.As(err, &failure) {
		return !failure.transient
	}

	return httpclient.IsPermanent(err)
}

// mayHaveRun reports whether the operation that failed with err may have taken effect, as the API didn't say it failed.
func mayHaveRun(err error) bool {
	var failure operationFailure

	return !errors.As(err, &failure) && httpclient.MayHaveRun(err)
}

func joinErrors(operationErrors []operationError) string {
	var messages []string

	for _, operationError := range operationErrors {
		var message string = operationError.Message

		if operationError.Extensions.Code != "" {
			message += " (" + operationError.Extensions.Code + ")"
		}

		messages = append(messages, message)
	}

	return strings.Join(messages, "; ")
}

// withResponseBody adds the masked response body to an HTTP status error.
func (client *Client) withResponseBody(ctx context.Context, err error) error {
	var statusError *httpclient.StatusError

	if !errors.As(err, &statusError) || len(statusError.Body) == 0 {
		return err
	}

	return fmt.Errorf("%w: %s", err, truncated(client.masked(ctx, string(statusError.Body)), client.options.QuotedBodyLimit))
}

// truncated returns text cut to limit bytes.
func truncated(text string, limit int) string {
	if len(text) <= limit {
		return text
	}

	return strings.ToValidUTF8(text[:limit], "") + "..."
}

// optional returns the variable of an optional argument, null when empty.
func optional(argument string) any {
	if argument == "" {
		return nil
	}

	return argument
}
