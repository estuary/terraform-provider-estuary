package estuarytest

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/estuary/terraform-provider-estuary/internal/catalog"
	"github.com/estuary/terraform-provider-estuary/internal/utils"
	"gopkg.in/yaml.v3"
)

// FlowctlPath is the path running a FlowctlCommand, which reads and writes the files of its caller.
const FlowctlPath string = "/flowctl"

const (
	dataPlaneIDTag string = "id-of-"
	importKey      string = "import"
	specFileName   string = "flow.yaml"
	configFileName string = "endpoint.config.yaml"
)

// specFileKeys are the spec file keys of each catalog type.
var specFileKeys map[string]string = map[string]string{
	captureType:         "captures",
	collectionType:      "collections",
	materializationType: "materializations",
}

// FlowctlCommand is a flowctl command line, run in Home.
type FlowctlCommand struct {
	Arguments []string
	Home      string
}

// name returns the subcommands of the command line.
func (command FlowctlCommand) name() string {
	var end int = slices.IndexFunc(command.Arguments, func(argument string) bool { return strings.HasPrefix(argument, "--") })

	if end < 0 {
		end = len(command.Arguments)
	}

	return strings.Join(command.Arguments[:end], " ")
}

// values returns every value of flag, joined to it or in the next argument.
func (command FlowctlCommand) values(flag string) []string {
	var values []string

	for index, argument := range command.Arguments {
		if value, isJoined := strings.CutPrefix(argument, flag+"="); isJoined {
			values = append(values, value)
		} else if argument == flag && index+1 < len(command.Arguments) {
			values = append(values, command.Arguments[index+1])
		}
	}

	return values
}

func (command FlowctlCommand) value(flag string) string {
	return strings.Join(command.values(flag), "")
}

func readYAMLFile(file string) (map[string]any, error) {
	var document map[string]any

	content, err := os.ReadFile(file)

	if err != nil {
		return nil, err
	}

	err = yaml.Unmarshal(content, &document)

	return document, err
}

func writeYAMLFile(file string, document any) error {
	content, err := yaml.Marshal(document)

	if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		return err
	}

	return os.WriteFile(file, content, 0600)
}

// newDraftSpec returns the draft spec of document, moving its expected publication ID out of the model.
func newDraftSpec(name string, catalogType string, document map[string]any) (DraftSpec, error) {
	expectPubID, _ := document[catalog.ExpectPubIDKey].(string)

	delete(document, catalog.ExpectPubIDKey)

	model, err := json.Marshal(document)

	return DraftSpec{CatalogName: name, CatalogType: catalogType, Model: model, ExpectPubID: expectPubID}, err
}

// document returns the model of spec along with its expected publication ID.
func (spec DraftSpec) document() (map[string]any, error) {
	model, err := decodeModel(spec.Model)

	if err == nil && model != nil && spec.ExpectPubID != "" {
		model[catalog.ExpectPubIDKey] = spec.ExpectPubID
	}

	return model, err
}

// readSpecFile returns the specs of file and the ones it imports, with their configs inlined.
func readSpecFile(file string) ([]DraftSpec, error) {
	var specs []DraftSpec

	document, err := readYAMLFile(file)

	if err != nil {
		return nil, err
	}

	imports, _ := document[importKey].([]any)

	for _, imported := range imports {
		importedSpecs, err := readSpecFile(filepath.Join(filepath.Dir(file), imported.(string)))

		if err != nil {
			return nil, err
		}

		specs = append(specs, importedSpecs...)
	}

	for catalogType, key := range specFileKeys {
		for name, model := range utils.Lookup(document, key) {
			for _, endpoint := range utils.Lookup(model, catalog.EndpointKey) {
				reference, isReference := utils.Lookup(endpoint)[catalog.ConfigKey].(string)

				if !isReference {
					continue
				}

				config, err := readYAMLFile(filepath.Join(filepath.Dir(file), reference))

				if err != nil {
					return nil, err
				}

				endpoint.(map[string]any)[catalog.ConfigKey] = config
			}

			spec, err := newDraftSpec(name, catalogType, model.(map[string]any))

			if err != nil {
				return nil, err
			}

			specs = append(specs, spec)
		}
	}

	return specs, nil
}

// writeSpecFiles writes specs in a directory each, imported from file, with their connector config in its own file.
func writeSpecFiles(file string, specs []DraftSpec) error {
	var imports []string

	for _, spec := range specs {
		model, err := spec.document()

		if err != nil {
			return err
		}

		var specFile string = filepath.Join(spec.CatalogName, specFileName)

		if connector := utils.Lookup(model, catalog.EndpointKey, catalog.ConnectorKey); connector != nil {
			if err := writeYAMLFile(filepath.Join(filepath.Dir(file), spec.CatalogName, configFileName), connector[catalog.ConfigKey]); err != nil {
				return err
			}

			connector[catalog.ConfigKey] = configFileName
		}

		if err := writeYAMLFile(filepath.Join(filepath.Dir(file), specFile), map[string]any{specFileKeys[spec.CatalogType]: map[string]any{spec.CatalogName: model}}); err != nil {
			return err
		}

		imports = append(imports, specFile)
	}

	if len(imports) == 0 {
		return nil
	}

	return writeYAMLFile(file, map[string]any{importKey: imports})
}

// liveDrafts returns the live specs of names, expecting their live publication ID.
func (estuary *Estuary) liveDrafts(names []string) []DraftSpec {
	var specs []DraftSpec

	for _, name := range names {
		if live, found := estuary.Live[name]; found {
			specs = append(specs, DraftSpec{CatalogName: name, CatalogType: live.CatalogType, Model: live.Model, ExpectPubID: live.LastPubID})
		}
	}

	return specs
}

// encryptedSpecs returns specs with their connector configs encrypted.
func (estuary *Estuary) encryptedSpecs(specs []DraftSpec) []DraftSpec {
	var encrypted []DraftSpec

	for _, spec := range specs {
		encrypted = append(encrypted, withModel(spec, func(model map[string]any) {
			config, isObject := utils.Lookup(model, catalog.EndpointKey, catalog.ConnectorKey)[catalog.ConfigKey].(map[string]any)

			if isObject && config[catalog.SopsKey] == nil {
				estuary.encrypt(config)
			}
		}))
	}

	return encrypted
}

// queryDataPlane answers the data plane queries of flowctl.
func (estuary *Estuary) queryDataPlane(command FlowctlCommand) (string, error) {
	var edges []any = []any{}

	variables, err := decodeModel([]byte(command.value("--variables")))

	if err != nil {
		return "", err
	}

	names, _ := variables["names"].([]any)
	ids, _ := variables["ids"].([]any)

	for _, name := range names {
		if live, found := estuary.Live[name.(string)]; found {
			edges = append(edges, map[string]any{"node": map[string]any{"catalogName": name, "liveSpec": map[string]any{"dataPlaneId": dataPlaneIDTag + live.DataPlaneName}}})
		}
	}

	for _, id := range ids {
		edges = append(edges, map[string]any{"node": map[string]any{"id": id, "name": strings.TrimPrefix(id.(string), dataPlaneIDTag)}})
	}

	reply, err := json.Marshal(map[string]any{"data": map[string]any{
		map[bool]string{true: "liveSpecs", false: "dataPlanes"}[len(names) > 0]: map[string]any{"edges": edges},
	}})

	return string(reply), err
}

// publishFile publishes the specs of the source file of command, failing on conflicts.
func (estuary *Estuary) publishFile(command FlowctlCommand) error {
	specs, err := readSpecFile(command.value("--source"))

	if err != nil {
		return err
	}

	if conflicts := estuary.publish(estuary.encryptedSpecs(specs), command.value("--init-data-plane")); len(conflicts) > 0 {
		return fmt.Errorf("publishing failed: %v", conflicts)
	}

	return nil
}

func (estuary *Estuary) discoverFile(command FlowctlCommand) error {
	specs, err := readSpecFile(command.value("--source"))

	if err != nil {
		return err
	}

	return writeSpecFiles(command.value("--source"), estuary.discover(specs))
}

func (estuary *Estuary) runFlowctl(command FlowctlCommand) (string, error) {
	var err error

	switch name := command.name(); name {
	case "catalog pull-specs":
		return "", writeSpecFiles(command.value("--target"), estuary.liveDrafts(command.values("--name")))
	case "catalog publish":
		return "", estuary.publishFile(command)
	case "catalog delete":
		estuary.publish([]DraftSpec{{CatalogName: command.value("--name")}}, "")
	case "discover":
		return "", estuary.discoverFile(command)
	case "draft create", "draft delete":
		delete(estuary.drafts, command.Home)
	case "draft author":
		estuary.drafts[command.Home], err = readSpecFile(command.value("--source"))
	case "draft test":
		estuary.drafts[command.Home] = estuary.validate(estuary.drafts[command.Home])
	case "draft develop":
		return "", writeSpecFiles(command.value("--target"), estuary.drafts[command.Home])
	case "raw graphql":
		return estuary.queryDataPlane(command)
	default:
		err = fmt.Errorf("unknown command %q", name)
	}

	return "", err
}

func (estuary *Estuary) serveFlowctl(writer http.ResponseWriter, body []byte) {
	var command FlowctlCommand

	_ = json.Unmarshal(body, &command)

	estuary.commands = append(estuary.commands, command.name())

	output, err := estuary.runFlowctl(command)

	if err != nil {
		http.Error(writer, err.Error(), http.StatusUnprocessableEntity)

		return
	}

	_, _ = io.WriteString(writer, output)
}
