package graphql_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/estuary/terraform-provider-estuary/internal/catalog"
	"github.com/estuary/terraform-provider-estuary/internal/estuarytest"
	"github.com/estuary/terraform-provider-estuary/internal/utils"
)

const (
	captureName         string = "acmeCo/shop/source-postgres"
	materializationName string = "acmeCo/analytics/materialize-postgres"
	dekafName           string = "acmeCo/events/dekaf-tinybird"
	secretsWarning      string = "Secrets changed outside Terraform"
	secretText          string = "hunter2"
	firstPassword       string = secretText + "\"q\\b<&>\n" + secretText + " second line"
	rotatedPassword     string = secretText + "-rotated"
	liveToken           string = secretText + "-changed-outside"
	logFile             string = "terraform.log"
	noChanges           int    = 0
	pendingChanges      int    = 2
)

// migrationVariables are the variables of testdata/migration.
type migrationVariables struct {
	FlowctlPath string   `json:"flowctl_path"`
	Token       string   `json:"token"`
	Password    string   `json:"password"`
	DataPlane   string   `json:"data_plane"`
	Tables      []string `json:"tables"`
}

// migration is a Terraform workspace whose provider reaches a fake Estuary through either backend.
type migration struct {
	estuary   *estuarytest.Estuary
	directory string
	cliConfig string
	variables migrationVariables
}

// newMigration returns the workspace of testdata/migration, skipping the test without Terraform.
func newMigration(test *testing.T) *migration {
	test.Helper()

	if _, err := exec.LookPath("terraform"); err != nil {
		test.Skip("terraform isn't on PATH")
	}

	var estuary *estuarytest.Estuary = &estuarytest.Estuary{}

	estuary.Finds(captureName, "public", map[string]string{
		"orders": "acmeCo/shop/public/orders",
		"users":  "acmeCo/shop/public/users",
		"events": "acmeCo/shop/public/events",
	})

	var serverURL string = estuary.Serve(test)
	var workspace *migration = &migration{
		estuary:   estuary,
		directory: test.TempDir(),
		cliConfig: filepath.Join(test.TempDir(), "terraform.rc"),
		variables: migrationVariables{
			FlowctlPath: installProgram(test, "flowctl", flowctlRole, serverURL),
			Token:       estuarytest.Token,
			Password:    firstPassword,
			DataPlane:   estuarytest.DataPlane,
			Tables:      []string{"orders"},
		},
	}
	var pluginDirectory string = filepath.Dir(installProgram(test, "terraform-provider-estuary", providerRole, serverURL))
	var cliConfig string = fmt.Sprintf("provider_installation {\n  dev_overrides {\n    %q = %q\n  }\n  direct {}\n}\n", "estuary/estuary", pluginDirectory)

	if err := os.CopyFS(workspace.directory, os.DirFS(filepath.Join("testdata", "migration"))); err != nil {
		test.Fatal(err)
	}

	if err := os.WriteFile(workspace.cliConfig, []byte(cliConfig), 0600); err != nil {
		test.Fatal(err)
	}

	return workspace
}

// terraform runs a command with the provider on backend, GraphQL without flowctl, returning its output and exit code.
func (workspace *migration) terraform(test *testing.T, backend string, arguments ...string) (string, int) {
	test.Helper()

	var exitError *exec.ExitError
	var command *exec.Cmd = exec.CommandContext(test.Context(), "terraform", arguments...)

	var variables migrationVariables = workspace.variables

	if backend == graphqlBackend {
		variables.FlowctlPath = filepath.Join(workspace.directory, "not-installed", "flowctl")
	}

	content, err := json.Marshal(variables)

	if err == nil {
		err = os.WriteFile(filepath.Join(workspace.directory, "terraform.tfvars.json"), content, 0600)
	}

	if err != nil {
		test.Fatal(err)
	}

	command.Dir = workspace.directory
	command.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"TMPDIR=" + os.Getenv("TMPDIR"),
		"HOME=" + filepath.Dir(workspace.cliConfig),
		"TF_CLI_CONFIG_FILE=" + workspace.cliConfig,
		"CHECKPOINT_DISABLE=1",
		"TF_LOG=TRACE",
		"TF_LOG_PATH=" + filepath.Join(workspace.directory, logFile),
		backendVariable + "=" + backend,
	}

	output, err := command.CombinedOutput()

	if err != nil && !errors.As(err, &exitError) {
		test.Fatal(err)
	}

	workspace.assertOnlyBackend(test, backend)
	workspace.assertNoSecrets(test, backend, output)

	return string(output), command.ProcessState.ExitCode()
}

// assertOnlyBackend checks that backend answered every call since the last command.
func (workspace *migration) assertOnlyBackend(test *testing.T, backend string) {
	test.Helper()

	commands, operations := workspace.estuary.TakeCalls()

	if backend == graphqlBackend && len(commands) > 0 || backend == flowctlBackend && len(operations) > 0 {
		test.Errorf("on %s: flowctl commands %v, GraphQL operations %v, want only its own", backend, commands, operations)
	}

	if len(commands)+len(operations) == 0 {
		test.Errorf("on %s: nothing reached Estuary", backend)
	}
}

// assertNoSecrets checks that the output, logs and state, and the specs GraphQL staged, hold no plaintext secret.
func (workspace *migration) assertNoSecrets(test *testing.T, backend string, output []byte) {
	test.Helper()

	var written map[string][]byte = map[string][]byte{"output": output}

	for _, file := range []string{logFile, "terraform.tfstate", "terraform.tfstate.backup"} {
		content, err := os.ReadFile(filepath.Join(workspace.directory, file))

		if err != nil && (file == logFile || !errors.Is(err, os.ErrNotExist)) {
			test.Fatal(err)
		}

		written[file] = content
	}

	for _, spec := range workspace.estuary.Staged {
		written["staged "+spec.CatalogName] = spec.Model
	}

	for name, content := range written {
		for _, secret := range []string{secretText, estuarytest.Token} {
			if bytes.Contains(content, []byte(secret)) {
				test.Errorf("on %s: the %s holds a plaintext secret", backend, name)
			}
		}
	}
}

func (workspace *migration) apply(test *testing.T, backend string) {
	test.Helper()

	if output, exitCode := workspace.terraform(test, backend, "apply", "-auto-approve", "-input=false", "-no-color"); exitCode != 0 {
		test.Fatalf("apply on %s:\n%s", backend, output)
	}
}

func (workspace *migration) assertPlan(test *testing.T, backend string, want int) {
	test.Helper()

	output, exitCode := workspace.terraform(test, backend, "plan", "-detailed-exitcode", "-input=false", "-no-color")

	if exitCode != want || strings.Contains(output, secretsWarning) {
		test.Fatalf("plan on %s exited with %d, want %d without a secrets warning:\n%s", backend, exitCode, want, output)
	}
}

// endpoint returns the live endpoint of name, its secrets encrypted.
func (workspace *migration) endpoint(name string) map[string]any {
	return utils.Lookup(workspace.estuary.Model(name), catalog.EndpointKey)
}

// collections returns the sorted collections the live entry name binds.
func (workspace *migration) collections(name string) []string {
	var collections []string

	for _, binding := range catalog.Bindings(workspace.estuary.Model(name)) {
		collections = append(collections, catalog.BindingCollection(binding))
	}

	slices.Sort(collections)

	return collections
}

// addUnmanagedBinding adds a binding to the live capture, as the dashboard would.
func addUnmanagedBinding(model map[string]any) {
	model[catalog.BindingsKey] = append(catalog.Bindings(model), map[string]any{
		catalog.ResourceKey: map[string]any{"namespace": "public", "stream": "legacy", catalog.ResourceMetaKey: map[string]any{"path": []any{"public", "legacy"}}},
		catalog.TargetKey:   "acmeCo/shop/public/legacy",
	})
}

func TestMigrationFromFlowctl(test *testing.T) {
	test.Parallel()

	var workspace *migration = newMigration(test)

	workspace.apply(test, flowctlBackend)
	workspace.estuary.Rewrite(captureName, addUnmanagedBinding)
	workspace.assertPlan(test, flowctlBackend, noChanges)

	var published int = workspace.estuary.Publications()
	var captureEndpoint map[string]any = workspace.endpoint(captureName)
	var materializationEndpoint map[string]any = workspace.endpoint(materializationName)

	workspace.assertPlan(test, graphqlBackend, noChanges)
	workspace.apply(test, graphqlBackend)

	if current := workspace.estuary.Publications(); current != published {
		test.Errorf("switching backends published %d times, want none", current-published)
	}

	workspace.variables.Tables = []string{"orders", "users"}

	workspace.assertPlan(test, graphqlBackend, pendingChanges)
	workspace.apply(test, graphqlBackend)

	if want := []string{"acmeCo/shop/public/legacy", "acmeCo/shop/public/orders", "acmeCo/shop/public/users"}; !slices.Equal(workspace.collections(captureName), want) {
		test.Errorf("capture collections = %v, want %v", workspace.collections(captureName), want)
	}

	if !reflect.DeepEqual(workspace.endpoint(captureName), captureEndpoint) || !reflect.DeepEqual(workspace.endpoint(materializationName), materializationEndpoint) {
		test.Error("adding a binding changed the encrypted endpoints, want the ones flowctl published")
	}

	if config := utils.Lookup(workspace.endpoint(dekafName), "dekaf", catalog.ConfigKey); config["token"] != nil || config[catalog.SopsKey] == nil {
		test.Error("the Dekaf token flowctl published in plaintext is still so, want it encrypted")
	}

	workspace.assertPlan(test, graphqlBackend, noChanges)
	workspace.assertPlan(test, flowctlBackend, noChanges)

	workspace.variables.Password = rotatedPassword

	workspace.apply(test, graphqlBackend)

	if reflect.DeepEqual(workspace.endpoint(captureName), captureEndpoint) {
		test.Error("changing the password kept the encrypted endpoint")
	}

	workspace.assertPlan(test, graphqlBackend, noChanges)
	workspace.assertPlan(test, flowctlBackend, noChanges)

	if output, exitCode := workspace.terraform(test, graphqlBackend, "destroy", "-auto-approve", "-input=false", "-no-color"); exitCode != 0 {
		test.Fatalf("destroy:\n%s", output)
	}

	if tasks := workspace.estuary.LiveTasks(); len(tasks) > 0 {
		test.Errorf("live after the destroy = %v, want nothing", tasks)
	}
}

func TestMigrationBackToFlowctl(test *testing.T) {
	test.Parallel()

	var workspace *migration = newMigration(test)

	workspace.apply(test, graphqlBackend)
	workspace.assertPlan(test, graphqlBackend, noChanges)
	workspace.assertPlan(test, flowctlBackend, noChanges)

	workspace.variables.Tables = []string{"orders", "users"}

	workspace.apply(test, flowctlBackend)
	workspace.assertPlan(test, graphqlBackend, noChanges)
}

// storeDeprecatedNames stores model as Estuary accepted it before renaming its fields, which flowctl still reads.
func storeDeprecatedNames(model map[string]any) {
	model["sourceCapture"] = model[catalog.SourceKey]

	delete(model, catalog.SourceKey)

	for _, binding := range catalog.Bindings(model) {
		var fields map[string]any = utils.Lookup(binding, "fields")

		if require, found := fields["require"]; found {
			fields["include"] = require

			delete(fields, "require")
		} else {
			delete(binding.(map[string]any), "fields")
		}
	}
}

func TestMigrationOfDeprecatedNames(test *testing.T) {
	test.Parallel()

	var workspace *migration = newMigration(test)

	workspace.apply(test, flowctlBackend)
	workspace.estuary.Rewrite(materializationName, storeDeprecatedNames)
	workspace.assertPlan(test, graphqlBackend, noChanges)

	workspace.variables.Tables = []string{"orders", "users"}

	workspace.apply(test, graphqlBackend)

	if model := workspace.estuary.Model(materializationName); model["sourceCapture"] != nil || model[catalog.SourceKey] == nil {
		test.Errorf("published model = %v, want only the current field names", model)
	}

	workspace.assertPlan(test, graphqlBackend, noChanges)
}

func TestMigrationOfPlaintextTokens(test *testing.T) {
	test.Parallel()

	var workspace *migration = newMigration(test)

	workspace.apply(test, flowctlBackend)

	workspace.estuary.EncryptionStatus = http.StatusBadRequest
	workspace.estuary.EncryptionReply = fmt.Sprintf(`{"error":"invalid config","instanceValue":{"token":%q}}`, liveToken)

	workspace.estuary.Rewrite(dekafName, func(model map[string]any) {
		utils.Lookup(model, catalog.EndpointKey, "dekaf", catalog.ConfigKey)["token"] = liveToken
	})

	workspace.variables.Tables = []string{"orders", "users"}

	output, exitCode := workspace.terraform(test, graphqlBackend, "apply", "-auto-approve", "-input=false", "-no-color")

	if exitCode == 0 || !strings.Contains(output, `"instanceValue":{"token":"***"}`) {
		test.Errorf("apply exited with %d, want the refused encryption with the live token masked:\n%s", exitCode, output)
	}
}

func TestMigrationRefusesUnmarkedSecrets(test *testing.T) {
	test.Parallel()

	var workspace *migration = newMigration(test)

	workspace.apply(test, flowctlBackend)

	var published map[string]any = workspace.endpoint(captureName)

	workspace.estuary.UnmarkedField = "password"
	workspace.variables.Password = rotatedPassword

	output, exitCode := workspace.terraform(test, graphqlBackend, "apply", "-auto-approve", "-input=false", "-no-color")

	if exitCode == 0 || !strings.Contains(strings.Join(strings.Fields(output), " "), "left a secret in plaintext") {
		test.Errorf("apply exited with %d, want the plaintext secret refused:\n%s", exitCode, output)
	}

	if !reflect.DeepEqual(workspace.endpoint(captureName), published) {
		test.Error("the refused apply changed the live endpoint")
	}
}
