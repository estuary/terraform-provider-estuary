package builder

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/estuary/terraform-provider-estuary/internal/catalog"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/capture"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/common/endpoint"
	"github.com/estuary/terraform-provider-estuary/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

var testNamedConnector Connector = Connector{
	TypeName:      "source_test",
	Image:         "ghcr.io/estuary/source-test:v1",
	ConnectorName: "source-test",
}

var testCaptureSpec CaptureSpec[testConfig, testResource] = CaptureSpec[testConfig, testResource]{
	Endpoint: endpoint.ConnectorSpec[testConfig]{
		Connector: endpoint.Connector[testConfig]{
			Image:  testNamedConnector.Image,
			Config: testConfig{Host: "db.example.com"},
		},
	},
}

type testCaptureEntry = entryResource[captureDocument[testConfig, testResource], CaptureSpec[testConfig, testResource]]

// newTestCaptureEntry returns a capture resource using backend under the acmeCo/ tenant.
func newTestCaptureEntry(backend *testBackend) *testCaptureEntry {
	var configureResp resource.ConfigureResponse

	entry := NewCapture[testConfig, testResource](testNamedConnector)().(*testCaptureEntry)

	entry.Configure(context.Background(), resource.ConfigureRequest{ProviderData: &catalog.Session{Backend: backend, Tenant: "acmeCo/"}}, &configureResp)

	return entry
}

// withValue returns value with the attribute at path set to raw, nil being null. A binding index in path addresses the
// binding at that index of value, see bindings.
func withValue(value tftypes.Value, path *tftypes.AttributePath, raw any) (tftypes.Value, error) {
	var steps []tftypes.AttributePathStep = path.Steps()

	if len(steps) > 1 && steps[0] == tftypes.AttributeName(bindingsAttribute) {
		if index, isIndex := steps[1].(tftypes.ElementKeyInt); isIndex {
			items, _, err := bindings(value)

			if err != nil || int(index) >= len(items) {
				return value, fmt.Errorf("value has no binding %d: %v", index, err)
			}

			steps[1] = tftypes.ElementKeyValue(items[index])
			path = tftypes.NewAttributePathWithSteps(steps)
		}
	}

	return withAttribute(value, path, func(current tftypes.Value) tftypes.Value {
		return tftypes.NewValue(current.Type(), raw)
	})
}

// testBackend is an in-memory catalog.Backend recording read, deleted, published and validated specs, failing
// publications with publishErr and validations with validateErr. Validations give each binding its table as path.
// DataPlanes records the data plane of each publication, discovery and validation, in order. Live entries run in
// dataPlane, unread when empty or failing with dataPlaneErr.
type testBackend struct {
	live         map[string]any
	dataPlane    string
	dataPlaneErr error
	dataPlanes   []string
	reads        []string
	deletes      []string
	published    map[string]any
	validated    []catalog.RawMaterialization
	discovered   map[string]map[string]any
	discovers    []catalog.RawCapture
	discovery    *catalog.Discovery
	resets       []string
	publishErr   error
	validateErr  error
}

func (backend *testBackend) ResourcePaths(_ context.Context, _ string, dataPlane string, spec catalog.MaterializationSpec) ([][]string, error) {
	var paths [][]string
	var raw catalog.RawMaterialization = spec.(catalog.RawMaterialization)

	backend.dataPlanes = append(backend.dataPlanes, dataPlane)

	backend.validated = append(backend.validated, raw)

	for _, binding := range catalog.Bindings(raw) {
		table, _ := catalog.BindingResource(binding)["table"].(string)

		paths = append(paths, []string{table})
	}

	return paths, backend.validateErr
}

func (backend *testBackend) PublishCapture(_ context.Context, name string, dataPlane string, spec catalog.CaptureSpec, resets []string, discovery *catalog.Discovery) error {
	backend.dataPlanes = append(backend.dataPlanes, dataPlane)
	backend.resets = resets
	backend.discovery = discovery

	backend.published = spec.(catalog.RawCapture)

	return backend.publishErr
}

func (backend *testBackend) PublishMaterialization(_ context.Context, name string, dataPlane string, spec catalog.MaterializationSpec) error {
	backend.dataPlanes = append(backend.dataPlanes, dataPlane)
	backend.published = spec.(catalog.RawMaterialization)

	return backend.publishErr
}

func (backend *testBackend) DeleteCatalogEntry(_ context.Context, name string) error {
	backend.deletes = append(backend.deletes, name)

	return nil
}

func (backend *testBackend) DiscoverCapture(_ context.Context, _ string, dataPlane string, spec catalog.CaptureSpec) (map[string]map[string]any, error) {
	backend.dataPlanes = append(backend.dataPlanes, dataPlane)
	backend.discovers = append(backend.discovers, spec.(catalog.RawCapture))

	return backend.discovered, nil
}

func (backend *testBackend) ReadDataPlane(_ context.Context, _ string) (string, error) {
	return backend.dataPlane, backend.dataPlaneErr
}

func (backend *testBackend) ReadSpec(_ context.Context, name string) (map[string]any, error) {
	backend.reads = append(backend.reads, name)

	return backend.live, nil
}

func TestResourceUpdateMergesLiveBindings(test *testing.T) {
	var ctx context.Context = context.Background()
	var updateResp resource.UpdateResponse
	var discovered map[string]any = map[string]any{"resource": map[string]any{"table": "events"}, "target": "acmeCo/events", "notBefore": "2026-01-01"}
	var backend *testBackend = &testBackend{
		live: map[string]any{
			"bindings": []any{
				discovered,
				map[string]any{"resource": map[string]any{"table": "users"}, "target": "acmeCo/users"},
				map[string]any{"resource": map[string]any{"table": "logs"}, "target": "acmeCo/logs"},
			},
		},
	}

	entry := newTestCaptureEntry(backend)

	var prior CaptureSpec[testConfig, testResource] = testCaptureSpec
	var planned CaptureSpec[testConfig, testResource] = testCaptureSpec

	prior.AutoDiscover = &capture.AutoDiscover{AddNewBindings: true}
	prior.Bindings = []capture.Binding[testResource]{
		{Resource: testResource{Table: "users"}, Target: "acmeCo/users"},
		{Resource: testResource{Table: "logs"}, Target: "acmeCo/logs"},
	}

	planned.AutoDiscover = prior.AutoDiscover
	planned.Bindings = []capture.Binding[testResource]{
		{Resource: testResource{Table: "users", Priority: 2}, Target: "acmeCo/users"},
		{Resource: testResource{Table: "orders"}, Target: "acmeCo/orders"},
	}

	priorValue, err := entry.codec.Value("movies", prior)

	if err != nil {
		test.Fatal(err)
	}

	planValue, err := entry.codec.Value("movies", planned)

	if err != nil {
		test.Fatal(err)
	}

	updateResp.State = tfsdk.State{Schema: entry.codec.Schema()}

	entry.Update(ctx, resource.UpdateRequest{
		State: tfsdk.State{Schema: entry.codec.Schema(), Raw: priorValue},
		Plan:  tfsdk.Plan{Schema: entry.codec.Schema(), Raw: planValue},
	}, &updateResp)

	if updateResp.Diagnostics.HasError() {
		test.Fatalf("update: %v", updateResp.Diagnostics)
	}

	var want []any = []any{
		discovered,
		map[string]any{"resource": map[string]any{"table": "users", "priority": 2}, "target": "acmeCo/users"},
		map[string]any{"resource": map[string]any{"table": "orders"}, "target": "acmeCo/orders"},
	}

	if !reflect.DeepEqual(backend.reads, []string{"acmeCo/movies/source-test"}) {
		test.Errorf("read specs of %v, want the catalog name", backend.reads)
	}

	if !reflect.DeepEqual(backend.published["bindings"], want) {
		test.Errorf("published bindings = %v, want %v", backend.published["bindings"], want)
	}

	if !updateResp.State.Raw.Equal(planValue) {
		test.Error("state differs from the plan, want only the planned bindings in state")
	}
}

func TestResourcePublishesPlannedBindingsWithoutMerge(test *testing.T) {
	var ctx context.Context = context.Background()
	var discovering CaptureSpec[testConfig, testResource] = testCaptureSpec
	var plain CaptureSpec[testConfig, testResource] = testCaptureSpec

	discovering.AutoDiscover = &capture.AutoDiscover{AddNewBindings: true}
	discovering.Bindings = []capture.Binding[testResource]{{Resource: testResource{Table: "orders"}, Target: "acmeCo/orders"}}
	plain.Bindings = discovering.Bindings

	expectations := map[string]struct {
		spec      CaptureSpec[testConfig, testResource]
		create    bool
		reads     int
		live      string
		discovery *catalog.Discovery
	}{
		"create with auto discover":                    {discovering, true, 0, "acmeCo/events", &catalog.Discovery{Collections: []string{"acmeCo/orders"}, AllBindings: true}},
		"create without auto discover":                 {plain, true, 0, "acmeCo/events", &catalog.Discovery{Collections: []string{"acmeCo/orders"}}},
		"update adding a collection":                   {plain, false, 1, "acmeCo/events", &catalog.Discovery{Collections: []string{"acmeCo/orders"}}},
		"update targeting a live binding's collection": {plain, false, 1, "acmeCo/orders", nil},
	}

	for name, expected := range expectations {
		var backend *testBackend = &testBackend{live: map[string]any{"bindings": []any{map[string]any{"target": expected.live}}}}

		entry := newTestCaptureEntry(backend)

		value, err := entry.codec.Value("movies", expected.spec)

		if err == nil && expected.spec.AutoDiscover == nil {
			value, err = withValue(value, keepUnmanagedBindingsPath, false)
		}

		if err != nil {
			test.Fatal(err)
		}

		var plan tfsdk.Plan = tfsdk.Plan{Schema: entry.codec.Schema(), Raw: value}
		var state tfsdk.State = tfsdk.State{Schema: entry.codec.Schema(), Raw: value}

		if expected.create {
			var createResp resource.CreateResponse = resource.CreateResponse{State: tfsdk.State{Schema: entry.codec.Schema()}}

			entry.Create(ctx, resource.CreateRequest{Plan: plan}, &createResp)
		} else {
			var updateResp resource.UpdateResponse = resource.UpdateResponse{State: tfsdk.State{Schema: entry.codec.Schema()}}

			entry.Update(ctx, resource.UpdateRequest{Plan: plan, State: state}, &updateResp)
		}

		var want []any = []any{map[string]any{"resource": map[string]any{"table": "orders"}, "target": "acmeCo/orders"}}

		if len(backend.reads) != expected.reads || !reflect.DeepEqual(backend.published["bindings"], want) {
			test.Errorf("%s: read %v and published %v, want %d reads and only the planned bindings", name, backend.reads, backend.published["bindings"], expected.reads)
		}

		if discovery := backend.discovery; discovery != nil {
			discovery.Identifier = nil
		}

		if !reflect.DeepEqual(backend.discovery, expected.discovery) {
			test.Errorf("%s: published with discovery %+v, want %+v", name, backend.discovery, expected.discovery)
		}
	}
}

func TestResourceModifyPlanSecretsHash(test *testing.T) {
	var ctx context.Context = context.Background()
	var priorSpec CaptureSpec[testConfig, testResource] = testCaptureSpec

	entry := newTestCaptureEntry(&testBackend{})

	priorSpec.Endpoint.Connector.Config.Password = "secret"

	priorValue, err := entry.codec.Value("movies", priorSpec)

	if err == nil {
		priorValue, err = entry.codec.secrets.nullSecrets(priorValue)
	}

	if err != nil {
		test.Fatal(err)
	}

	stored, err := hashSecret("secret")

	if err != nil {
		test.Fatal(err)
	}

	expectations := map[string]struct {
		password string
		unknown  bool
		create   bool
		stored   bool
		want     any
		warn     bool
	}{
		"keeps the hash of an unchanged secret":           {password: "secret", stored: true, want: stored},
		"plans and warns about a changed secret":          {password: "rotated", stored: true, want: tftypes.UnknownValue, warn: true},
		"plans a secret without a hash":                   {password: "secret", want: tftypes.UnknownValue},
		"plans the secret of a created entry":             {password: "secret", create: true, want: tftypes.UnknownValue},
		"plans and warns about a secret not known yet":    {unknown: true, stored: true, want: tftypes.UnknownValue, warn: true},
		"plans a secret not known yet without a hash":     {unknown: true, want: tftypes.UnknownValue},
		"plans a secret not known yet of a created entry": {unknown: true, create: true, want: tftypes.UnknownValue},
		"plans and warns about a removed secret":          {stored: true, warn: true},
		"plans the removed secret of a created entry":     {create: true},
	}

	for name, expected := range expectations {
		var plannedSpec CaptureSpec[testConfig, testResource] = testCaptureSpec

		plannedSpec.Endpoint.Connector.Config.Password = expected.password

		configValue, err := entry.codec.Value("movies", plannedSpec)

		if err != nil {
			test.Fatal(err)
		}

		if expected.unknown {
			configValue, err = withValue(configValue, testPasswordPath, tftypes.UnknownValue)
		}

		if err != nil {
			test.Fatal(err)
		}

		planValue, err := entry.codec.secrets.nullSecrets(configValue)

		if err != nil {
			test.Fatal(err)
		}

		var stateValue tftypes.Value = priorValue

		if expected.stored {
			stateValue, err = withValue(priorValue, testPasswordHashPath, stored)
		}

		if expected.create {
			stateValue = tftypes.NewValue(entry.codec.Schema().Type().TerraformType(ctx), nil)
		}

		if err != nil {
			test.Fatal(err)
		}

		var modifyPlanReq resource.ModifyPlanRequest = resource.ModifyPlanRequest{
			State:  tfsdk.State{Schema: entry.codec.Schema(), Raw: stateValue},
			Plan:   tfsdk.Plan{Schema: entry.codec.Schema(), Raw: planValue},
			Config: tfsdk.Config{Schema: entry.codec.Schema(), Raw: configValue},
		}
		var modifyPlanResp resource.ModifyPlanResponse = resource.ModifyPlanResponse{Plan: modifyPlanReq.Plan}

		entry.ModifyPlan(ctx, modifyPlanReq, &modifyPlanResp)

		if modifyPlanResp.Diagnostics.HasError() {
			test.Errorf("%s: %v", name, modifyPlanResp.Diagnostics)
			continue
		}

		hash, err := attributeValue(modifyPlanResp.Plan.Raw, testPasswordHashPath)

		if err != nil {
			test.Fatal(err)
		}

		if want := tftypes.NewValue(tftypes.String, expected.want); !hash.Equal(want) {
			test.Errorf("%s: planned password_hash = %v, want %v", name, hash, want)
		}

		var warnings diag.Diagnostics = modifyPlanResp.Diagnostics.Warnings()

		if warned := len(warnings) == 1; warned != expected.warn || len(warnings) > 1 {
			test.Errorf("%s: warnings = %v, want a secret warning %v", name, warnings, expected.warn)
		}

		if expected.warn {
			if _, located := warnings[0].(diag.DiagnosticWithPath); located || !strings.HasPrefix(warnings[0].Detail(), "config.password ") {
				test.Errorf("%s: warning = %v, want it without an attribute path, naming config.password", name, warnings[0])
			}
		}
	}
}

// TestResourceModifyPlanValidatesConnectorRules checks that a plan breaking a connector rule fails, as when ignore_changes
// keeps state values beside a valid configuration, unless the endpoint is unchanged, which the apply keeps as it is live.
func TestResourceModifyPlanValidatesConnectorRules(test *testing.T) {
	var ctx context.Context = context.Background()
	var knownHosts string = "bastion.example.com ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAICgvE6rQYkfQGXKCdDuM5E0v1DG4uDzGqizWTZBE/9QX"
	var tunnelPath *tftypes.AttributePath = configPath.WithAttributeName("ssh_forwarding")
	var knownHostsPath *tftypes.AttributePath = tunnelPath.WithAttributeName("known_hosts")
	var skipPath *tftypes.AttributePath = tunnelPath.WithAttributeName("skip_host_key_verification")
	var keyHashPath *tftypes.AttributePath = tunnelPath.WithAttributeName("private_key_hash")
	var imagePath *tftypes.AttributePath = tftypes.NewAttributePath().WithAttributeName(imageAttribute)
	var spec CaptureSpec[endpoint.NetworkTunnel, testResource]

	entry := NewCapture[endpoint.NetworkTunnel, testResource](testNamedConnector)().(*entryResource[captureDocument[endpoint.NetworkTunnel, testResource], CaptureSpec[endpoint.NetworkTunnel, testResource]])

	spec.Endpoint.Connector.Image = testNamedConnector.Image
	spec.Endpoint.Connector.Config.SSHForwarding = &endpoint.SSHForwarding{SSHEndpoint: "ssh://ec2-user@bastion.example.com:22"}

	base, err := entry.codec.Value("movies", spec)

	if err == nil {
		base, err = entry.codec.secrets.nullSecrets(base)
	}

	if err != nil {
		test.Fatal(err)
	}

	expectations := map[string]struct {
		state   map[*tftypes.AttributePath]any
		plan    map[*tftypes.AttributePath]any
		create  bool
		wantErr string
	}{
		"keeps the skip beside new known hosts": {
			state:   map[*tftypes.AttributePath]any{skipPath: true},
			plan:    map[*tftypes.AttributePath]any{skipPath: true, knownHostsPath: knownHosts},
			wantErr: "config.ssh_forwarding: known_hosts and skip_host_key_verification are both set",
		},
		"keeps the known hosts beside a new skip": {
			state:   map[*tftypes.AttributePath]any{knownHostsPath: knownHosts},
			plan:    map[*tftypes.AttributePath]any{skipPath: true, knownHostsPath: knownHosts},
			wantErr: "config.ssh_forwarding: known_hosts and skip_host_key_verification are both set",
		},
		"keeps unset known hosts without the skip": {
			state:   map[*tftypes.AttributePath]any{skipPath: true},
			wantErr: "config.ssh_forwarding: set known_hosts",
		},
		"replaces the skip with known hosts": {
			state: map[*tftypes.AttributePath]any{skipPath: true},
			plan:  map[*tftypes.AttributePath]any{knownHostsPath: knownHosts},
		},
		"known hosts not known yet": {
			state: map[*tftypes.AttributePath]any{skipPath: true},
			plan:  map[*tftypes.AttributePath]any{skipPath: true, knownHostsPath: tftypes.UnknownValue},
		},
		"unchanged tunnel without either":                {},
		"tunnel without either, on a new entry":          {create: true, wantErr: "config.ssh_forwarding: set known_hosts"},
		"tunnel without either, with a new image":        {plan: map[*tftypes.AttributePath]any{imagePath: "ghcr.io/estuary/source-test:v2"}, wantErr: "config.ssh_forwarding: set known_hosts"},
		"tunnel without either, with its secret removed": {state: map[*tftypes.AttributePath]any{keyHashPath: "<hash>"}, wantErr: "config.ssh_forwarding: set known_hosts"},
	}

	for name, expected := range expectations {
		var stateValue tftypes.Value = base
		var planValue tftypes.Value = base

		for path, raw := range expected.state {
			stateValue, err = withValue(stateValue, path, raw)

			if err != nil {
				test.Fatal(err)
			}
		}

		for path, raw := range expected.plan {
			planValue, err = withValue(planValue, path, raw)

			if err != nil {
				test.Fatal(err)
			}
		}

		if expected.create {
			stateValue = tftypes.NewValue(base.Type(), nil)
		}

		var modifyPlanReq resource.ModifyPlanRequest = resource.ModifyPlanRequest{
			State:  tfsdk.State{Schema: entry.codec.Schema(), Raw: stateValue},
			Plan:   tfsdk.Plan{Schema: entry.codec.Schema(), Raw: planValue},
			Config: tfsdk.Config{Schema: entry.codec.Schema(), Raw: planValue},
		}
		var modifyPlanResp resource.ModifyPlanResponse = resource.ModifyPlanResponse{Plan: modifyPlanReq.Plan}

		entry.ModifyPlan(ctx, modifyPlanReq, &modifyPlanResp)

		var errors diag.Diagnostics = modifyPlanResp.Diagnostics.Errors()

		if expected.wantErr == "" && len(errors) > 0 {
			test.Errorf("%s: errors %v, want none", name, errors)
		}

		if expected.wantErr != "" && (len(errors) != 1 || !strings.HasPrefix(errors[0].Detail(), expected.wantErr)) {
			test.Errorf("%s: errors %v, want one starting with %q", name, errors, expected.wantErr)
		}

		for _, diagnostic := range errors {
			if _, located := diagnostic.(diag.DiagnosticWithPath); located {
				test.Errorf("%s: error %v, want it without an attribute path, whose source Terraform would print", name, diagnostic)
			}
		}
	}
}

func TestResourceUpdateKeepsUnchangedSecrets(test *testing.T) {
	var ctx context.Context = context.Background()
	var priorSpec CaptureSpec[testConfig, testResource] = testCaptureSpec
	var sealed map[string]any = map[string]any{
		"endpoint": map[string]any{
			"connector": map[string]any{
				"image":  testNamedConnector.Image,
				"config": map[string]any{"host": "db.example.com", "password_sops": "ENC[AES256_GCM,data:abc,type:str]", "sops": map[string]any{"mac": "<encrypted>"}},
			},
		},
		"bindings": []any{},
	}

	priorSpec.Endpoint.Connector.Config.Password = "secret"

	stored, err := hashSecret(priorSpec.Endpoint.Connector.Config.Password)

	if err != nil {
		test.Fatal(err)
	}

	var sealedWithExtras map[string]any = map[string]any{
		"endpoint": map[string]any{
			"connector": map[string]any{
				"image":  testNamedConnector.Image,
				"config": map[string]any{"host": "db.example.com", "ratio": 0.5, "unmodeled": true, "password_sops": "ENC[AES256_GCM,data:abc,type:str]", "sops": map[string]any{"mac": "<encrypted>"}},
			},
		},
		"bindings": []any{},
	}

	var sealedOtherImage map[string]any = map[string]any{
		"endpoint": map[string]any{
			"connector": map[string]any{
				"image":  "ghcr.io/estuary/source-other:v1",
				"config": map[string]any{"host": "db.example.com", "password_sops": "ENC[AES256_GCM,data:abc,type:str]", "sops": map[string]any{"mac": "<encrypted>"}},
			},
		},
		"bindings": []any{},
	}

	expectations := map[string]struct {
		live      map[string]any
		host      string
		password  string
		sealed    bool
		plaintext map[string]any
	}{
		"publishes the planned image over another live one":        {sealedOtherImage, "db.example.com", "secret", false, map[string]any{"host": "db.example.com", "password": "secret"}},
		"keeps the sealed endpoint of an unchanged config":         {sealed, "db.example.com", "secret", true, nil},
		"keeps the sealed endpoint holding fields Terraform skips": {sealedWithExtras, "db.example.com", "secret", true, nil},
		"publishes a changed config":                               {sealed, "other.example.com", "secret", false, map[string]any{"host": "other.example.com", "password": "secret"}},
		"publishes changed secrets":                                {sealed, "db.example.com", "rotated", false, map[string]any{"host": "db.example.com", "password": "rotated"}},
		"publishes removed secrets":                                {sealed, "db.example.com", "", false, map[string]any{"host": "db.example.com"}},
	}

	for name, expected := range expectations {
		var backend *testBackend = &testBackend{live: expected.live}
		var plannedSpec CaptureSpec[testConfig, testResource] = testCaptureSpec

		entry := newTestCaptureEntry(backend)

		plannedSpec.Endpoint.Connector.Config = testConfig{Host: expected.host, Password: expected.password}
		plannedSpec.Bindings = []capture.Binding[testResource]{{Resource: testResource{Table: "orders"}, Target: "acmeCo/orders"}}

		priorValue, err := entry.codec.Value("movies", priorSpec)

		if err != nil {
			test.Fatal(err)
		}

		configValue, err := entry.codec.Value("movies", plannedSpec)

		if err != nil {
			test.Fatal(err)
		}

		stateValue, err := entry.codec.secrets.nullSecrets(priorValue)

		if err == nil {
			stateValue, err = withValue(stateValue, testPasswordHashPath, stored)
		}

		if err != nil {
			test.Fatal(err)
		}

		planValue, err := entry.codec.secrets.nullSecrets(configValue)

		if err == nil {
			planValue, _, err = entry.codec.secrets.planHashes(planValue, configValue, stateValue)
		}

		if err != nil {
			test.Fatal(err)
		}

		var updateResp resource.UpdateResponse = resource.UpdateResponse{State: tfsdk.State{Schema: entry.codec.Schema()}}

		entry.Update(ctx, resource.UpdateRequest{
			State:  tfsdk.State{Schema: entry.codec.Schema(), Raw: stateValue},
			Plan:   tfsdk.Plan{Schema: entry.codec.Schema(), Raw: planValue},
			Config: tfsdk.Config{Schema: entry.codec.Schema(), Raw: configValue},
		}, &updateResp)

		if updateResp.Diagnostics.HasError() {
			test.Errorf("%s: update: %v", name, updateResp.Diagnostics)
			continue
		}

		if expected.sealed && !reflect.DeepEqual(backend.published["endpoint"], expected.live["endpoint"]) {
			test.Errorf("%s: published endpoint = %v, want the sealed live endpoint", name, backend.published["endpoint"])
		}

		if config := utils.Lookup(backend.published, "endpoint", "connector", "config"); !expected.sealed && !reflect.DeepEqual(config, expected.plaintext) {
			test.Errorf("%s: published config = %v, want the planned config with its secrets", name, config)
		}

		if password, _ := attributeValue(updateResp.State.Raw, testPasswordPath); !password.IsNull() {
			test.Errorf("%s: state password = %v, want none in state", name, password)
		}

		hash, err := attributeValue(updateResp.State.Raw, testPasswordHashPath)

		if err != nil {
			test.Fatal(err)
		}

		var text string

		if expected.password == "" && !hash.IsNull() {
			test.Errorf("%s: state password_hash = %v, want null for the removed secret", name, hash)
		}

		if expected.password != "" && (hash.As(&text) != nil || !verifySecret(expected.password, text)) {
			test.Errorf("%s: state password_hash = %v, want the hash of the planned password", name, hash)
		}
	}
}

func TestResourceModifyPlanReplacesOnCatalogNameChange(test *testing.T) {
	var ctx context.Context = context.Background()

	entry := newTestCaptureEntry(&testBackend{})

	expectations := map[string]struct {
		state   string
		plan    string
		stored  string
		replace bool
		warn    bool
	}{
		"unchanged name":                 {"movies", "movies", "", false, false},
		"adds the tenant":                {"movies", "acmeCo/movies", "", false, false},
		"adds the connector name":        {"movies", "movies/source-test", "", false, false},
		"writes the catalog name":        {"movies", "acmeCo/movies/source-test", "", false, false},
		"drops the full catalog name":    {"acmeCo/movies/source-test", "movies", "", false, false},
		"renames the entry":              {"movies", "films", "", true, false},
		"moves to another tenant":        {"movies", "otherCo/movies", "", true, false},
		"keeps the stored catalog name":  {"movies", "movies", "acmeCo/movies/source-test", false, false},
		"renames a stored entry":         {"movies", "films", "acmeCo/movies/source-test", true, false},
		"moves with the provider tenant": {"movies", "movies", "oldCo/movies/source-test", true, true},
	}

	for name, expected := range expectations {
		stateValue, err := entry.codec.Value(expected.state, testCaptureSpec)

		if err == nil && expected.stored != "" {
			stateValue, err = withCatalogName(stateValue, expected.stored)
		}

		if err != nil {
			test.Fatal(err)
		}

		planValue, err := entry.codec.Value(expected.plan, testCaptureSpec)

		if err != nil {
			test.Fatal(err)
		}

		var modifyPlanReq resource.ModifyPlanRequest = resource.ModifyPlanRequest{
			State: tfsdk.State{Schema: entry.codec.Schema(), Raw: stateValue},
			Plan:  tfsdk.Plan{Schema: entry.codec.Schema(), Raw: planValue},
		}
		var modifyPlanResp resource.ModifyPlanResponse = resource.ModifyPlanResponse{Plan: modifyPlanReq.Plan}

		entry.ModifyPlan(ctx, modifyPlanReq, &modifyPlanResp)

		if modifyPlanResp.Diagnostics.HasError() {
			test.Errorf("%s: %v", name, modifyPlanResp.Diagnostics)
			continue
		}

		if replace := len(modifyPlanResp.RequiresReplace) > 0; replace != expected.replace {
			test.Errorf("%s: %s -> %s requires replace = %v, want %v", name, expected.state, expected.plan, replace, expected.replace)
		}

		var warnings diag.Diagnostics = modifyPlanResp.Diagnostics.Warnings()

		if warned := len(warnings) == 1 && strings.HasPrefix(warnings[0].Summary(), "Provider tenant changed: oldCo/movies/source-test"); warned != expected.warn {
			test.Errorf("%s: warnings = %v, want a tenant change warning %v", name, warnings, expected.warn)
		}

		var planned string = entry.catalogName(expected.plan)

		if got := blockAttribute(modifyPlanResp.Plan.Raw, catalogNameAttribute, tftypes.String); !got.Equal(tftypes.NewValue(tftypes.String, planned)) {
			test.Errorf("%s: planned catalog_name = %v, want %s", name, got, planned)
		}
	}
}

func TestResourceAddressesTheStoredCatalogName(test *testing.T) {
	var ctx context.Context = context.Background()
	var backend *testBackend = &testBackend{live: liveCapture()}

	entry := newTestCaptureEntry(backend)

	stateValue, err := entry.codec.Value("movies", testCaptureSpec)

	if err == nil {
		stateValue, err = withCatalogName(stateValue, "oldCo/movies/source-test")
	}

	if err != nil {
		test.Fatal(err)
	}

	var state tfsdk.State = tfsdk.State{Schema: entry.codec.Schema(), Raw: stateValue}
	var readResp resource.ReadResponse = resource.ReadResponse{State: state}
	var deleteResp resource.DeleteResponse

	entry.Read(ctx, resource.ReadRequest{State: state}, &readResp)
	entry.Delete(ctx, resource.DeleteRequest{State: state}, &deleteResp)

	if readResp.Diagnostics.HasError() || deleteResp.Diagnostics.HasError() {
		test.Fatalf("read: %v, delete: %v", readResp.Diagnostics, deleteResp.Diagnostics)
	}

	if _, found := entry.newLiveReader(ctx, stateValue)(); !found {
		test.Fatal("plan-time live read failed")
	}

	if !reflect.DeepEqual(backend.reads, []string{"oldCo/movies/source-test", "oldCo/movies/source-test"}) || !reflect.DeepEqual(backend.deletes, []string{"oldCo/movies/source-test"}) {
		test.Errorf("read %v and deleted %v, want the stored catalog name for refreshes, plan-time reads and deletes, not the acmeCo/ tenant one", backend.reads, backend.deletes)
	}
}

func TestResourceStoresTheCatalogName(test *testing.T) {
	var ctx context.Context = context.Background()
	var want tftypes.Value = tftypes.NewValue(tftypes.String, "acmeCo/movies/source-test")

	entry := newTestCaptureEntry(&testBackend{live: liveCapture()})

	legacy, err := entry.codec.Value("movies", testCaptureSpec)

	if err != nil {
		test.Fatal(err)
	}

	var readResp resource.ReadResponse = resource.ReadResponse{State: tfsdk.State{Schema: entry.codec.Schema(), Raw: legacy}}

	entry.Read(ctx, resource.ReadRequest{State: readResp.State}, &readResp)

	var importResp resource.ImportStateResponse = resource.ImportStateResponse{
		State: tfsdk.State{Schema: entry.codec.Schema(), Raw: tftypes.NewValue(entry.codec.Schema().Type().TerraformType(ctx), nil)},
	}

	entry.ImportState(ctx, resource.ImportStateRequest{ID: "acmeCo/movies/source-test"}, &importResp)

	if readResp.Diagnostics.HasError() || importResp.Diagnostics.HasError() {
		test.Fatalf("read: %v, import: %v", readResp.Diagnostics, importResp.Diagnostics)
	}

	if got := blockAttribute(readResp.State.Raw, catalogNameAttribute, tftypes.String); !got.Equal(want) {
		test.Errorf("refreshed catalog_name = %v, want %v filled in for state written before it existed", got, want)
	}

	if got := blockAttribute(importResp.State.Raw, catalogNameAttribute, tftypes.String); !got.Equal(want) {
		test.Errorf("imported catalog_name = %v, want %v", got, want)
	}
}

func TestResourceImportStateReadsLiveSpec(test *testing.T) {
	var ctx context.Context = context.Background()
	var discovering CaptureSpec[testConfig, testResource] = testCaptureSpec
	var sharded CaptureSpec[testConfig, testResource] = testCaptureSpec

	discovering.AutoDiscover = &capture.AutoDiscover{AddNewBindings: true, EvolveIncompatibleCollections: true}
	sharded.Shards = catalog.Shards{"disable": true, "logLevel": "debug", "hotStandbys": int64(1)}

	expectations := map[string]struct {
		live map[string]any
		want CaptureSpec[testConfig, testResource]
		warn bool
	}{
		"leaves discovered bindings unmanaged": {
			live: map[string]any{
				"autoDiscover": map[string]any{"addNewBindings": true, "evolveIncompatibleCollections": true},
				"endpoint":     map[string]any{"connector": map[string]any{"image": testNamedConnector.Image, "config": map[string]any{"host": "db.example.com"}}},
				"bindings":     []any{map[string]any{"resource": map[string]any{"table": "users"}, "target": "acmeCo/users"}},
			},
			want: discovering,
		},
		"leaves bindings unmanaged without discovery": {
			live: map[string]any{
				"endpoint": map[string]any{"connector": map[string]any{"image": testNamedConnector.Image, "config": map[string]any{"host": "db.example.com"}}},
				"bindings": []any{map[string]any{"resource": map[string]any{"table": "users", "_meta": map[string]any{"path": []any{"users"}}}, "target": "acmeCo/users"}},
			},
			want: testCaptureSpec,
		},
		"warns about unmanaged fields": {
			live: map[string]any{
				"endpoint": map[string]any{"connector": map[string]any{"image": testNamedConnector.Image, "config": map[string]any{"host": "db.example.com"}}},
				"bindings": []any{},
				"interval": "5m",
			},
			want: testCaptureSpec,
			warn: true,
		},
		"imports the shard settings": {
			live: map[string]any{
				"endpoint": map[string]any{"connector": map[string]any{"image": testNamedConnector.Image, "config": map[string]any{"host": "db.example.com"}}},
				"bindings": []any{},
				"shards":   map[string]any{"disable": true, "logLevel": "debug", "hotStandbys": 1},
			},
			want: sharded,
		},
	}

	for name, expected := range expectations {
		var backend *testBackend = &testBackend{live: expected.live}

		entry := newTestCaptureEntry(backend)

		var importResp resource.ImportStateResponse = resource.ImportStateResponse{
			State: tfsdk.State{
				Schema: entry.codec.Schema(),
				Raw:    tftypes.NewValue(entry.codec.Schema().Type().TerraformType(ctx), nil),
			},
		}

		entry.ImportState(ctx, resource.ImportStateRequest{ID: "acmeCo/movies/source-test"}, &importResp)

		if importResp.Diagnostics.HasError() {
			test.Errorf("%s: import: %v", name, importResp.Diagnostics)
			continue
		}

		want, err := entry.codec.Value("acmeCo/movies", expected.want)

		if err != nil {
			test.Fatal(err)
		}

		if !reflect.DeepEqual(backend.reads, []string{"acmeCo/movies/source-test"}) {
			test.Errorf("%s: read specs of %v, want the import ID", name, backend.reads)
		}

		stateWithoutLive, err := nullAttributes(importResp.State.Raw, computedByRead)

		if err != nil {
			test.Fatal(err)
		}

		if !stateWithoutLive.Equal(want) {
			test.Errorf("%s: imported state = %v, want %v", name, importResp.State.Raw, want)
		}

		if warned := importResp.Diagnostics.WarningsCount() > 0; warned != expected.warn {
			test.Errorf("%s: warned = %v, want %v", name, warned, expected.warn)
		}
	}
}

func TestResourceImportStateRejectsMissingEntry(test *testing.T) {
	var ctx context.Context = context.Background()

	entry := newTestCaptureEntry(&testBackend{})

	var importResp resource.ImportStateResponse = resource.ImportStateResponse{
		State: tfsdk.State{
			Schema: entry.codec.Schema(),
			Raw:    tftypes.NewValue(entry.codec.Schema().Type().TerraformType(ctx), nil),
		},
	}

	entry.ImportState(ctx, resource.ImportStateRequest{ID: "acmeCo/missing/source-test"}, &importResp)

	if !importResp.Diagnostics.HasError() {
		test.Error("ImportState accepted a catalog entry that doesn't exist")
	}
}

func TestResourceImportStateAddsTheTenantAndConnectorName(test *testing.T) {
	var ctx context.Context = context.Background()

	for _, id := range []string{"movies", "acmeCo/movies"} {
		var backend *testBackend = &testBackend{live: liveCapture()}

		entry := newTestCaptureEntry(backend)

		var importResp resource.ImportStateResponse = resource.ImportStateResponse{
			State: tfsdk.State{
				Schema: entry.codec.Schema(),
				Raw:    tftypes.NewValue(entry.codec.Schema().Type().TerraformType(ctx), nil),
			},
		}

		entry.ImportState(ctx, resource.ImportStateRequest{ID: id}, &importResp)

		if importResp.Diagnostics.HasError() {
			test.Fatalf("%s: import: %v", id, importResp.Diagnostics)
		}

		if !reflect.DeepEqual(backend.reads, []string{"acmeCo/movies/source-test"}) {
			test.Errorf("%s: read specs of %v, want the documented shorthand resolved to acmeCo/movies/source-test", id, backend.reads)
		}
	}
}

func TestResourceImportStateKeepsNamesEndingInTheConnectorName(test *testing.T) {
	var ctx context.Context = context.Background()
	var backend *testBackend = &testBackend{live: liveCapture()}
	var name types.String

	entry := newTestCaptureEntry(backend)

	var importResp resource.ImportStateResponse = resource.ImportStateResponse{
		State: tfsdk.State{
			Schema: entry.codec.Schema(),
			Raw:    tftypes.NewValue(entry.codec.Schema().Type().TerraformType(ctx), nil),
		},
	}

	entry.ImportState(ctx, resource.ImportStateRequest{ID: "acmeCo/source-test"}, &importResp)

	if importResp.Diagnostics.HasError() {
		test.Fatalf("import: %v", importResp.Diagnostics)
	}

	importResp.Diagnostics.Append(importResp.State.GetAttribute(ctx, path.Root(nameAttribute), &name)...)

	if !reflect.DeepEqual(backend.reads, []string{"acmeCo/source-test"}) || name.ValueString() != "acmeCo/source-test" {
		test.Errorf("read specs of %v into name %q, want the import ID for both", backend.reads, name.ValueString())
	}
}

func TestResourcePublishAssertsThePublicationRead(test *testing.T) {
	var ctx context.Context = context.Background()
	var mismatch error = fmt.Errorf("expected publication ID was not matched: %w", catalog.ErrPublicationConflict)
	var buildFailed error = errors.New("failed with status: buildFailed")
	var planned CaptureSpec[testConfig, testResource] = testCaptureSpec

	planned.Bindings = []capture.Binding[testResource]{{Resource: testResource{Table: "orders"}, Target: "acmeCo/orders"}}

	expectations := map[string]struct {
		create     bool
		publishErr error
		want       any
		hint       string
	}{
		"create asserts no entry has the name":       {create: true, want: catalog.NewEntryPubID},
		"create failure suggests an import":          {create: true, publishErr: mismatch, want: catalog.NewEntryPubID, hint: "terraform import"},
		"update asserts the live publication":        {create: false, want: "10:a5:1e:b0:27:dc:fe:5a"},
		"update failure suggests planning once more": {create: false, publishErr: mismatch, want: "10:a5:1e:b0:27:dc:fe:5a", hint: "run terraform plan and apply again"},
		"create build failure suggests nothing":      {create: true, publishErr: buildFailed, want: catalog.NewEntryPubID},
		"update build failure suggests nothing":      {create: false, publishErr: buildFailed, want: "10:a5:1e:b0:27:dc:fe:5a"},
	}

	for name, expected := range expectations {
		var live map[string]any = liveCapture()
		var diagnostics diag.Diagnostics

		live[catalog.ExpectPubIDKey] = "10:a5:1e:b0:27:dc:fe:5a"

		var backend *testBackend = &testBackend{live: live, publishErr: expected.publishErr}

		entry := newTestCaptureEntry(backend)

		value, err := entry.codec.Value("movies", planned)

		if err == nil {
			value, err = withValue(value, keepUnmanagedBindingsPath, false)
		}

		if err != nil {
			test.Fatal(err)
		}

		var plan tfsdk.Plan = tfsdk.Plan{Schema: entry.codec.Schema(), Raw: value}

		if expected.create {
			var createResp resource.CreateResponse = resource.CreateResponse{State: tfsdk.State{Schema: entry.codec.Schema()}}

			entry.Create(ctx, resource.CreateRequest{Plan: plan}, &createResp)

			diagnostics = createResp.Diagnostics
		} else {
			var updateResp resource.UpdateResponse = resource.UpdateResponse{State: tfsdk.State{Schema: entry.codec.Schema()}}

			entry.Update(ctx, resource.UpdateRequest{Plan: plan, State: tfsdk.State{Schema: entry.codec.Schema(), Raw: value}}, &updateResp)

			diagnostics = updateResp.Diagnostics
		}

		if got := backend.published[catalog.ExpectPubIDKey]; got != expected.want {
			test.Errorf("%s: published expectPubId = %v, want %v", name, got, expected.want)
		}

		if failed := diagnostics.HasError(); failed != (expected.publishErr != nil) {
			test.Errorf("%s: failed = %v, want %v: %v", name, failed, expected.publishErr != nil, diagnostics)
		}

		if expected.publishErr != nil && expected.hint != "" && !strings.Contains(diagnostics.Errors()[0].Detail(), expected.hint) {
			test.Errorf("%s: error = %q, want it to say %q", name, diagnostics.Errors()[0].Detail(), expected.hint)
		}

		if detail := diagnostics.Errors(); expected.publishErr != nil && expected.hint == "" && detail[0].Detail() != expected.publishErr.Error() {
			test.Errorf("%s: error = %q, want only the publication error", name, detail[0].Detail())
		}
	}
}

func TestResourceKeepsThePublicationIDOutOfState(test *testing.T) {
	var ctx context.Context = context.Background()
	var live map[string]any = liveCapture()

	live[catalog.ExpectPubIDKey] = "10:a5:1e:b0:27:dc:fe:5a"

	entry := newTestCaptureEntry(&testBackend{live: live})

	stateValue, err := entry.codec.Value("movies", testCaptureSpec)

	if err != nil {
		test.Fatal(err)
	}

	var readResp resource.ReadResponse = resource.ReadResponse{State: tfsdk.State{Schema: entry.codec.Schema(), Raw: stateValue}}
	var importResp resource.ImportStateResponse = resource.ImportStateResponse{
		State: tfsdk.State{Schema: entry.codec.Schema(), Raw: tftypes.NewValue(entry.codec.Schema().Type().TerraformType(ctx), nil)},
	}

	entry.Read(ctx, resource.ReadRequest{State: readResp.State}, &readResp)
	entry.ImportState(ctx, resource.ImportStateRequest{ID: "acmeCo/movies/source-test"}, &importResp)

	if readResp.Diagnostics.HasError() || readResp.Diagnostics.WarningsCount() > 0 {
		test.Errorf("read: %v, want the publication ID left out quietly", readResp.Diagnostics)
	}

	if importResp.Diagnostics.HasError() || importResp.Diagnostics.WarningsCount() > 0 {
		test.Errorf("import: %v, want no unmanaged field warning for the publication ID", importResp.Diagnostics)
	}
}

func TestResourceConfigureRejectsUnknownProviderData(test *testing.T) {
	var configureResp resource.ConfigureResponse

	NewCapture[testConfig, testResource](testNamedConnector)().(resource.ResourceWithConfigure).Configure(context.Background(), resource.ConfigureRequest{ProviderData: "backend"}, &configureResp)

	if !configureResp.Diagnostics.HasError() {
		test.Error("Configure accepted provider data that is not a *catalog.Session")
	}
}

func TestResourceUpdateKeepsUnmanagedLiveSettings(test *testing.T) {
	var ctx context.Context = context.Background()

	expectations := map[string]struct {
		prior catalog.Shards
		plan  catalog.Shards
		want  any
	}{
		"keeps the live shards Terraform never set": {nil, nil, map[string]any{"disable": true}},
		"publishes the planned shards":              {nil, catalog.Shards{"logLevel": "warn"}, map[string]any{"logLevel": "warn"}},
		"removes the shards the plan removes":       {catalog.Shards{"logLevel": "debug"}, nil, nil},
	}

	for name, expected := range expectations {
		var prior CaptureSpec[testConfig, testResource] = testCaptureSpec
		var planned CaptureSpec[testConfig, testResource] = testCaptureSpec
		var backend *testBackend = &testBackend{live: map[string]any{
			"endpoint": map[string]any{"connector": map[string]any{"image": testNamedConnector.Image, "config": map[string]any{"host": "db.example.com"}}},
			"bindings": []any{},
			"shards":   map[string]any{"disable": true},
		}}

		entry := newTestCaptureEntry(backend)

		prior.Shards = expected.prior
		planned.Shards = expected.plan
		planned.Bindings = []capture.Binding[testResource]{{Resource: testResource{Table: "orders"}, Target: "acmeCo/orders"}}

		priorValue, err := entry.codec.Value("movies", prior)

		if err != nil {
			test.Fatal(err)
		}

		planValue, err := entry.codec.Value("movies", planned)

		if err != nil {
			test.Fatal(err)
		}

		var updateResp resource.UpdateResponse = resource.UpdateResponse{State: tfsdk.State{Schema: entry.codec.Schema()}}

		entry.Update(ctx, resource.UpdateRequest{
			State:  tfsdk.State{Schema: entry.codec.Schema(), Raw: priorValue},
			Plan:   tfsdk.Plan{Schema: entry.codec.Schema(), Raw: planValue},
			Config: tfsdk.Config{Schema: entry.codec.Schema(), Raw: planValue},
		}, &updateResp)

		if updateResp.Diagnostics.HasError() {
			test.Fatalf("%s: update: %v", name, updateResp.Diagnostics)
		}

		if shards, published := backend.published["shards"]; (expected.want == nil && published) || (expected.want != nil && !reflect.DeepEqual(shards, expected.want)) {
			test.Errorf("%s: published shards = %v, want %v", name, shards, expected.want)
		}
	}
}

func TestResourceUpdateKeepsResourceMetadata(test *testing.T) {
	var ctx context.Context = context.Background()
	var spec CaptureSpec[testConfig, testResource] = testCaptureSpec
	var backend *testBackend = &testBackend{live: map[string]any{
		"endpoint": map[string]any{"connector": map[string]any{"image": testNamedConnector.Image, "config": map[string]any{"host": "db.example.com"}}},
		"bindings": []any{
			map[string]any{"resource": map[string]any{"table": "users", "_meta": map[string]any{"path": []any{"users"}}}, "target": "acmeCo/users"},
		},
	}}

	entry := newTestCaptureEntry(backend)

	spec.Bindings = []capture.Binding[testResource]{
		{Resource: testResource{Table: "users", Priority: 2}, Target: "acmeCo/users"},
		{Resource: testResource{Table: "orders"}, Target: "acmeCo/orders"},
	}

	value, err := entry.codec.Value("movies", spec)

	if err != nil {
		test.Fatal(err)
	}

	var updateResp resource.UpdateResponse = resource.UpdateResponse{State: tfsdk.State{Schema: entry.codec.Schema()}}

	entry.Update(ctx, resource.UpdateRequest{
		State:  tfsdk.State{Schema: entry.codec.Schema(), Raw: value},
		Plan:   tfsdk.Plan{Schema: entry.codec.Schema(), Raw: value},
		Config: tfsdk.Config{Schema: entry.codec.Schema(), Raw: value},
	}, &updateResp)

	if updateResp.Diagnostics.HasError() {
		test.Fatalf("update: %v", updateResp.Diagnostics)
	}

	var want []any = []any{
		map[string]any{"resource": map[string]any{"table": "users", "priority": 2, "_meta": map[string]any{"path": []any{"users"}}}, "target": "acmeCo/users"},
		map[string]any{"resource": map[string]any{"table": "orders"}, "target": "acmeCo/orders"},
	}

	if !reflect.DeepEqual(backend.published["bindings"], want) {
		test.Errorf("published bindings = %v, want the live resource path kept on users only", backend.published["bindings"])
	}
}

func TestKeepUnmanagedBindings(test *testing.T) {
	var ctx context.Context = context.Background()
	var discovering CaptureSpec[testConfig, testResource] = testCaptureSpec
	var plain CaptureSpec[testConfig, testResource] = testCaptureSpec
	var backend *testBackend = &testBackend{live: liveCapture(map[string]any{"target": "acmeCo/events"})}
	var readLive liveReader

	discovering.AutoDiscover = &capture.AutoDiscover{AddNewBindings: true}
	plain.Bindings = []capture.Binding[testResource]{{Resource: testResource{Table: "orders"}, Target: "acmeCo/orders"}}
	discovering.Bindings = plain.Bindings

	entry := newTestCaptureEntry(backend)

	kept, err := entry.codec.Value("movies", plain)

	if err != nil {
		test.Fatal(err)
	}

	managed, err := withValue(kept, keepUnmanagedBindingsPath, false)

	if err != nil {
		test.Fatal(err)
	}

	discovered, err := entry.codec.Value("movies", discovering)

	if err == nil {
		discovered, err = withValue(discovered, keepUnmanagedBindingsPath, false)
	}

	if err != nil {
		test.Fatal(err)
	}

	var updateResp resource.UpdateResponse = resource.UpdateResponse{State: tfsdk.State{Schema: entry.codec.Schema()}}

	entry.Update(ctx, resource.UpdateRequest{Plan: tfsdk.Plan{Schema: entry.codec.Schema(), Raw: kept}, State: tfsdk.State{Schema: entry.codec.Schema(), Raw: kept}}, &updateResp)

	if published, _ := backend.published["bindings"].([]any); len(published) != 2 {
		test.Errorf("published bindings = %v, want the undeclared live binding kept by default", backend.published["bindings"])
	}

	if diagnostics := entry.validateKeepUnmanagedBindings(discovered); !diagnostics.HasError() ||
		!strings.Contains(diagnostics[0].Summary(), "auto_discover") {
		test.Errorf("diagnostics = %v, want false rejected with auto_discover", diagnostics)
	}

	if diagnostics := entry.validateKeepUnmanagedBindings(managed); diagnostics.HasError() {
		test.Errorf("diagnostics = %v, want false accepted without auto_discover", diagnostics)
	}

	readLive = entry.newLiveReader(ctx, kept)

	warnings := entry.warnUnmanagedBindingsRemoval(testPairing(test, entry.catalogType.resourcePath, managed, kept, readLive))

	if len(warnings) != 1 || !strings.Contains(warnings[0].Detail(), "- acmeCo/events\n") || strings.Contains(warnings[0].Detail(), "acmeCo/orders") {
		test.Errorf("warnings = %v, want only the undeclared events binding listed", warnings)
	}

	if warnings := entry.warnUnmanagedBindingsRemoval(testPairing(test, entry.catalogType.resourcePath, managed, managed, readLive)); len(warnings) != 0 {
		test.Errorf("warnings = %v, want none once state already manages every binding", warnings)
	}
}

func TestResourceApplyRejectsCredentialsUnknownAtPlan(test *testing.T) {
	type credentialsConfig struct {
		Address     string `yaml:"address" credentials:"forbidden"`
		SSHEndpoint string `yaml:"sshEndpoint,omitempty" credentials:"password"`
	}

	var ctx context.Context = context.Background()
	var configureResp resource.ConfigureResponse

	expectations := map[string]struct {
		config credentialsConfig
		paths  []string
	}{
		"forbidden user info":    {credentialsConfig{Address: "mongodb://flow_capture:secret@123.4.567.89:27017"}, []string{"config.address"}},
		"forbidden token option": {credentialsConfig{Address: "mongodb://123.4.567.89:27017?password=secret"}, []string{"config.address"}},
		"password in ssh":        {credentialsConfig{Address: "123.4.567.89:27017", SSHEndpoint: "ssh://ec2-user:secret@123.4.567.90:22"}, []string{"config.ssh_endpoint"}},
		"user without password":  {credentialsConfig{Address: "123.4.567.89:27017", SSHEndpoint: "ssh://ec2-user@123.4.567.90:22"}, nil},
		"host and options only":  {credentialsConfig{Address: "mongodb+srv://cluster0.123456789.mongodb.net?authSource=admin"}, nil},
	}

	for name, expected := range expectations {
		var backend *testBackend = &testBackend{}
		var spec CaptureSpec[credentialsConfig, testResource] = CaptureSpec[credentialsConfig, testResource]{
			Endpoint: endpoint.ConnectorSpec[credentialsConfig]{
				Connector: endpoint.Connector[credentialsConfig]{Image: testNamedConnector.Image, Config: expected.config},
			},
			Bindings: []capture.Binding[testResource]{{Resource: testResource{Table: "orders"}, Target: "acmeCo/orders"}},
		}

		entry := NewCapture[credentialsConfig, testResource](testNamedConnector)().(*entryResource[captureDocument[credentialsConfig, testResource], CaptureSpec[credentialsConfig, testResource]])

		entry.Configure(ctx, resource.ConfigureRequest{ProviderData: &catalog.Session{Backend: backend, Tenant: "acmeCo/"}}, &configureResp)

		value, err := entry.codec.Value("movies", spec)

		if err == nil {
			value, err = withValue(value, keepUnmanagedBindingsPath, false)
		}

		if err != nil {
			test.Fatal(err)
		}

		var createResp resource.CreateResponse = resource.CreateResponse{State: tfsdk.State{Schema: entry.codec.Schema()}}

		entry.Create(ctx, resource.CreateRequest{Plan: tfsdk.Plan{Schema: entry.codec.Schema(), Raw: value}}, &createResp)

		if expected.paths == nil {
			if createResp.Diagnostics.HasError() || backend.published == nil {
				test.Errorf("%s: published %v with %v, want the spec published", name, backend.published, createResp.Diagnostics)
			}

			continue
		}

		if !createResp.Diagnostics.HasError() || backend.published != nil || !createResp.State.Raw.IsNull() {
			test.Errorf("%s: published %v and stored %v, want the apply to fail first", name, backend.published, createResp.State.Raw)

			continue
		}

		for _, path := range expected.paths {
			if detail := createResp.Diagnostics.Errors()[0].Detail(); !strings.Contains(detail, path) || strings.Contains(detail, "secret") {
				test.Errorf("%s: error = %q, want it to name %s without the credentials", name, detail, path)
			}
		}
	}
}

func TestRemovedBindingsNameEachResource(test *testing.T) {
	var entry *testCaptureEntry = newTestCaptureEntry(&testBackend{})
	var planned CaptureSpec[testConfig, testResource] = testCaptureSpec
	var prior CaptureSpec[testConfig, testResource] = testCaptureSpec

	planned.Bindings = []capture.Binding[testResource]{{Resource: testResource{Table: "users"}, Target: "acmeCo/users"}}
	prior.Bindings = []capture.Binding[testResource]{
		{Resource: testResource{Table: "orders"}, Target: "acmeCo/orders"},
		{Resource: testResource{Table: "orders_archive"}, Target: "acmeCo/orders"},
		{Resource: testResource{Table: "users"}, Target: "acmeCo/users"},
		{Resource: testResource{Table: "orders"}, Target: "acmeCo/orders"},
	}

	plan, err := entry.codec.Value("movies", planned)

	if err != nil {
		test.Fatal(err)
	}

	state, err := entry.codec.Value("movies", prior)

	if err != nil {
		test.Fatal(err)
	}

	removed, isKnown := testPairing(test, entry.catalogType.resourcePath, plan, state, nil).removedBindings()

	if want := []string{"acmeCo/orders (orders)", "acmeCo/orders (orders_archive)"}; !isKnown || !reflect.DeepEqual(removed, want) {
		test.Errorf("removed = %q (%v), want each removed resource of acmeCo/orders listed once", removed, isKnown)
	}
}
