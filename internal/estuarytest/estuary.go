// Package estuarytest is an in-memory Estuary for tests, reached through GraphQL and flowctl commands over one catalog.
// It declares its own wire types, so a backend that misspells a field fails its tests.
package estuarytest

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/estuary/terraform-provider-estuary/internal/catalog"
	"gopkg.in/yaml.v3"
)

// Token is the API token Estuary accepts, and DataPlane a data plane entries can run in.
const (
	Token     string = "test-api-token"
	DataPlane string = "ops/dp/private/acmeCo/example-data-plane"
)

// Catalog types of Estuary.
const (
	captureType         string = "capture"
	collectionType      string = "collection"
	materializationType string = "materialization"
)

// encryptedSuffix ends the name of each encrypted config field.
const encryptedSuffix string = "_sops"

// secretFields are the config fields Estuary encrypts, as the endpoint schemas of the tested connectors tag them.
var secretFields []string = []string{"password", "privateKey", "token"}

// resourcePathFields are the resource fields naming its path, for the tested connectors.
var resourcePathFields []string = []string{"database", "collection", "namespace", "stream", "schema", "table", "topic_name"}

// LiveSpec is a published catalog entry.
type LiveSpec struct {
	CatalogType   string          `json:"catalogType"`
	LastPubID     string          `json:"lastPubId"`
	DataPlaneName string          `json:"dataPlaneName"`
	Model         json.RawMessage `json:"model"`
}

// DraftSpec is a drafted catalog entry, deleting the live one without a CatalogType.
type DraftSpec struct {
	CatalogName string          `json:"catalogName"`
	CatalogType string          `json:"catalogType"`
	Model       json.RawMessage `json:"model"`
	ExpectPubID string          `json:"expectPubId,omitempty"`
}

// Reply is an HTTP reply sent as it is.
type Reply struct {
	Status int
	Body   string
}

// DraftError is why a discovery or publication of a draft failed.
type DraftError struct {
	CatalogName string `json:"catalogName"`
	Detail      string `json:"detail"`
}

// publication is a publication of a draft, or its validation with dryRun.
type publication struct {
	draftID   string
	dataPlane string
	dryRun    bool
}

// Estuary is an in-memory Estuary whose jobs succeed unless set otherwise. UnmarkedField is a secret no schema marks,
// OperationOutages how often each operation fails first, and Operations and the next fields record requests.
type Estuary struct {
	Live              map[string]LiveSpec
	Discovered        []DraftSpec
	Validated         []DraftSpec
	PublicationStatus []string
	DiscoverStatus    string
	DraftErrors       []DraftError
	OperationErrors   map[string]string
	OperationOutages  map[string]int
	OperationReplies  map[string]Reply
	LockFailures      []string
	EncryptionStatus  int
	EncryptionReply   string
	UnmarkedField     string
	DefaultImageTag   string

	Operations []string
	Staged     []DraftSpec
	Variables  map[string]map[string]any
	Encrypted  []string

	mutex        sync.Mutex
	drafts       map[string][]DraftSpec
	publications map[string]publication
	created      int
	published    int
	encryptions  int
	commands     []string
	violations   []string
}

// decodeModel decodes a JSON model, typing its numbers as YAML does.
func decodeModel(content []byte) (map[string]any, error) {
	var model map[string]any

	err := yaml.Unmarshal(content, &model)

	return model, err
}

// samePubID compares publication IDs, whose colons Estuary ignores.
func samePubID(left string, right string) bool {
	return strings.ReplaceAll(left, ":", "") == strings.ReplaceAll(right, ":", "")
}

// withModel returns spec with its model changed by change.
func withModel(spec DraftSpec, change func(model map[string]any)) DraftSpec {
	model, err := decodeModel(spec.Model)

	if err != nil || model == nil {
		return spec
	}

	change(model)

	spec.Model, _ = json.Marshal(model)

	return spec
}

// recordResourcePaths sets the resource path of each binding of model, as validation does.
func recordResourcePaths(model map[string]any) {
	for _, binding := range catalog.Bindings(model) {
		var resource map[string]any = catalog.BindingResource(binding)
		var path []any

		for _, field := range resourcePathFields {
			if component, isSet := resource[field].(string); isSet {
				path = append(path, component)
			}
		}

		if len(path) > 0 {
			resource[catalog.ResourceMetaKey] = map[string]any{"path": path}
		}
	}
}

// encryptSecrets replaces the secret fields of config with values unique to this encryption.
func (estuary *Estuary) encryptSecrets(config map[string]any) {
	for _, field := range slices.Sorted(maps.Keys(config)) {
		if nested, isObject := config[field].(map[string]any); isObject {
			estuary.encryptSecrets(nested)
		}

		if slices.Contains(secretFields, field) && field != estuary.UnmarkedField {
			delete(config, field)

			config[field+encryptedSuffix] = fmt.Sprintf("ENC[AES256_GCM,nonce:%d]", estuary.encryptions)
		}
	}
}

func (estuary *Estuary) encrypt(config map[string]any) {
	estuary.encryptions++

	estuary.encryptSecrets(config)

	config[catalog.SopsKey] = map[string]any{"encrypted_suffix": encryptedSuffix, "mac": fmt.Sprintf("ENC[AES256_GCM,mac:%d]", estuary.encryptions)}
}

// discover returns specs merged with what discovery finds.
func (estuary *Estuary) discover(specs []DraftSpec) []DraftSpec {
	for _, found := range estuary.Discovered {
		index := slices.IndexFunc(specs, func(spec DraftSpec) bool { return spec.CatalogName == found.CatalogName })

		if index < 0 {
			specs = append(specs, found)

			continue
		}

		specs[index] = withModel(specs[index], func(model map[string]any) {
			foundModel, _ := decodeModel(found.Model)

			maps.Copy(model, foundModel)
		})
	}

	return specs
}

func (estuary *Estuary) validate(specs []DraftSpec) []DraftSpec {
	if estuary.Validated != nil {
		return estuary.Validated
	}

	var validated []DraftSpec

	for _, spec := range specs {
		validated = append(validated, withModel(spec, recordResourcePaths))
	}

	return validated
}

// conflicts returns an error for each spec whose expected publication ID isn't the live one.
func (estuary *Estuary) conflicts(specs []DraftSpec) []DraftError {
	var conflicts []DraftError

	for _, spec := range specs {
		var lastPubID string = catalog.NewEntryPubID

		if live, found := estuary.Live[spec.CatalogName]; found {
			lastPubID = live.LastPubID
		}

		if spec.ExpectPubID != "" && !samePubID(spec.ExpectPubID, lastPubID) {
			conflicts = append(conflicts, DraftError{
				CatalogName: spec.CatalogName,
				Detail:      fmt.Sprintf("expected publication ID %s was not matched, it is actually %s", spec.ExpectPubID, lastPubID),
			})
		}
	}

	return conflicts
}

// publish makes specs live, new ones in dataPlane, unless one conflicts.
func (estuary *Estuary) publish(specs []DraftSpec, dataPlane string) []DraftError {
	if conflicts := estuary.conflicts(specs); len(conflicts) > 0 {
		return conflicts
	}

	if estuary.Live == nil {
		estuary.Live = map[string]LiveSpec{}
	}

	estuary.published++

	for _, spec := range estuary.validate(specs) {
		if spec.CatalogType == "" {
			delete(estuary.Live, spec.CatalogName)

			continue
		}

		if current, found := estuary.Live[spec.CatalogName]; found {
			dataPlane = current.DataPlaneName
		}

		estuary.Live[spec.CatalogName] = LiveSpec{
			CatalogType:   spec.CatalogType,
			LastPubID:     fmt.Sprintf("%016x", estuary.published),
			DataPlaneName: dataPlane,
			Model:         withModel(spec, func(model map[string]any) { delete(model, catalog.ResetKey) }).Model,
		}
	}

	return nil
}

// Finds makes discovery bind each table of namespace to its collection in the capture.
func (estuary *Estuary) Finds(capture string, namespace string, tables map[string]string) {
	var bindings []any

	for table, collection := range tables {
		bindings = append(bindings, map[string]any{"resource": map[string]any{"namespace": namespace, "stream": table}, "target": collection})

		estuary.Discovered = append(estuary.Discovered, DraftSpec{
			CatalogName: collection,
			CatalogType: collectionType,
			Model:       json.RawMessage(`{"key":["/id"],"schema":{"type":"object"}}`),
		})
	}

	model, _ := json.Marshal(map[string]any{"bindings": bindings})

	estuary.Discovered = append(estuary.Discovered, DraftSpec{CatalogName: capture, CatalogType: captureType, Model: model})
}

// Model returns the live model of name, nil when it isn't live.
func (estuary *Estuary) Model(name string) map[string]any {
	estuary.mutex.Lock()

	defer estuary.mutex.Unlock()

	model, _ := decodeModel(estuary.Live[name].Model)

	return model
}

// Rewrite changes the stored model of name without publishing it.
func (estuary *Estuary) Rewrite(name string, change func(model map[string]any)) {
	estuary.mutex.Lock()

	defer estuary.mutex.Unlock()

	var live LiveSpec = estuary.Live[name]

	live.Model = withModel(DraftSpec{Model: live.Model}, change).Model

	estuary.Live[name] = live
}

// LiveTasks returns the names of the live captures and materializations.
func (estuary *Estuary) LiveTasks() []string {
	estuary.mutex.Lock()

	defer estuary.mutex.Unlock()

	return slices.DeleteFunc(slices.Sorted(maps.Keys(estuary.Live)), func(name string) bool {
		return estuary.Live[name].CatalogType == collectionType
	})
}

// Publications returns how many publications succeeded.
func (estuary *Estuary) Publications() int {
	estuary.mutex.Lock()

	defer estuary.mutex.Unlock()

	return estuary.published
}

// TakeCalls returns the flowctl commands and GraphQL operations received since the last call.
func (estuary *Estuary) TakeCalls() ([]string, []string) {
	estuary.mutex.Lock()

	defer estuary.mutex.Unlock()

	var commands, operations []string = estuary.commands, estuary.Operations

	estuary.commands, estuary.Operations = nil, nil

	return commands, operations
}

// ServeHTTP answers GraphQL operations, config encryption and flowctl commands.
func (estuary *Estuary) ServeHTTP(writer http.ResponseWriter, received *http.Request) {
	estuary.mutex.Lock()

	defer estuary.mutex.Unlock()

	body, _ := io.ReadAll(received.Body)

	switch received.URL.Path {
	case encryptionPath:
		estuary.serveEncryption(writer, received, body)
	case FlowctlPath:
		estuary.serveFlowctl(writer, body)
	default:
		estuary.serveGraphql(writer, received, body)
	}
}

// Serve starts Estuary for the duration of the test and returns its URL.
func (estuary *Estuary) Serve(test *testing.T) string {
	test.Helper()

	estuary.drafts = map[string][]DraftSpec{}
	estuary.publications = map[string]publication{}
	estuary.Variables = map[string]map[string]any{}

	var server *httptest.Server = httptest.NewServer(estuary)

	test.Cleanup(func() {
		server.Close()

		for _, violation := range estuary.violations {
			test.Error(violation)
		}
	})

	return server.URL
}

// AssertOperations checks the GraphQL operations received, in order.
func (estuary *Estuary) AssertOperations(test *testing.T, want ...string) {
	test.Helper()

	if !reflect.DeepEqual(estuary.Operations, want) {
		test.Errorf("operations = %v, want %v", estuary.Operations, want)
	}
}

// AssertStaged checks the specs staged in drafts, in order.
func (estuary *Estuary) AssertStaged(test *testing.T, want ...DraftSpec) {
	test.Helper()

	got, _ := json.Marshal(estuary.Staged)
	expected, _ := json.Marshal(want)

	if string(got) != string(expected) {
		test.Errorf("staged =\n%s\nwant\n%s", got, expected)
	}
}
