package provider

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/estuary/terraform-provider-estuary/internal/catalog"
	"github.com/estuary/terraform-provider-estuary/internal/flowctl"
	"github.com/estuary/terraform-provider-estuary/internal/graphql"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-log/tflogtest"
)

// configure runs Configure on a provider configuration of the given attribute values, null when left out.
func configure(ctx context.Context, values map[string]tftypes.Value) provider.ConfigureResponse {
	var schemaResp provider.SchemaResponse
	var configureResp provider.ConfigureResponse
	var estuaryProvider *EstuaryProvider = &EstuaryProvider{}

	estuaryProvider.Schema(ctx, provider.SchemaRequest{}, &schemaResp)

	var configType tftypes.Object = schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	var attributes map[string]tftypes.Value = map[string]tftypes.Value{}

	for attribute, attributeType := range configType.AttributeTypes {
		attributes[attribute] = tftypes.NewValue(attributeType, nil)
	}

	for attribute, value := range values {
		attributes[attribute] = value
	}

	estuaryProvider.Configure(ctx, provider.ConfigureRequest{
		Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: tftypes.NewValue(configType, attributes)},
	}, &configureResp)

	return configureResp
}

func TestConfigureRejectsUnknownSettings(test *testing.T) {
	test.Setenv("FLOW_AUTH_TOKEN", "ambient-token")
	test.Setenv("ESTUARY_TENANT", "ambientCo/")

	for _, attribute := range []string{"backend", "token", "tenant", "flowctl_path", "data_plane"} {
		configureResp := configure(context.Background(), map[string]tftypes.Value{attribute: tftypes.NewValue(tftypes.String, tftypes.UnknownValue)})

		if !configureResp.Diagnostics.HasError() || configureResp.ResourceData != nil {
			test.Errorf("%s: diagnostics = %v, session = %v, want an error and no session falling back to the environment",
				attribute, configureResp.Diagnostics, configureResp.ResourceData)
		}
	}
}

func TestConfigurePrefersSettingsOverTheEnvironment(test *testing.T) {
	test.Setenv("FLOW_AUTH_TOKEN", "ambient-token")
	test.Setenv("ESTUARY_TENANT", "ambientCo/")

	expectations := map[string]struct {
		values map[string]tftypes.Value
		want   string
	}{
		"configured tenant":  {map[string]tftypes.Value{"tenant": tftypes.NewValue(tftypes.String, "acmeCo")}, "acmeCo/"},
		"environment tenant": {map[string]tftypes.Value{}, "ambientCo/"},
		"configured token":   {map[string]tftypes.Value{"token": tftypes.NewValue(tftypes.String, "configured-token")}, "ambientCo/"},
	}

	for name, expected := range expectations {
		configureResp := configure(context.Background(), expected.values)

		session, _ := configureResp.ResourceData.(*catalog.Session)

		if configureResp.Diagnostics.HasError() || session == nil || session.Tenant != expected.want {
			test.Errorf("%s: session = %v (%v), want tenant %s", name, session, configureResp.Diagnostics, expected.want)
		}
	}
}

func TestConfigureSetsTheSessionDataPlane(test *testing.T) {
	test.Setenv("FLOW_AUTH_TOKEN", "ambient-token")

	expectations := map[string]struct {
		environment string
		values      map[string]tftypes.Value
		want        string
	}{
		"configured data plane":  {"ops/dp/public/ambient", map[string]tftypes.Value{"data_plane": tftypes.NewValue(tftypes.String, "ops/dp/public/configured")}, "ops/dp/public/configured"},
		"environment data plane": {"ops/dp/public/ambient", map[string]tftypes.Value{}, "ops/dp/public/ambient"},
		"no data plane":          {"", map[string]tftypes.Value{}, ""},
	}

	for name, expected := range expectations {
		test.Setenv("ESTUARY_DATA_PLANE", expected.environment)

		configureResp := configure(context.Background(), expected.values)

		session, _ := configureResp.ResourceData.(*catalog.Session)

		if configureResp.Diagnostics.HasError() || session == nil || session.DataPlane != expected.want {
			test.Errorf("%s: session = %v (%v), want data plane %q", name, session, configureResp.Diagnostics, expected.want)
		}
	}
}

func TestConfigureSelectsTheBackend(test *testing.T) {
	var flowctlPath string = filepath.Join(test.TempDir(), "flowctl")

	if err := os.WriteFile(flowctlPath, nil, 0700); err != nil {
		test.Fatal(err)
	}

	test.Setenv("FLOW_AUTH_TOKEN", "ambient-token")
	test.Setenv("PATH", "")

	expectations := map[string]struct {
		environment string
		settings    map[string]string
		want        catalog.Backend
		wantError   string
	}{
		"default":                       {settings: map[string]string{"flowctl_path": flowctlPath}, want: &flowctl.Client{}},
		"default without flowctl":       {wantError: `set backend to "graphql"`},
		"configured without flowctl":    {settings: map[string]string{"backend": "graphql"}, want: &graphql.Client{}},
		"environment without flowctl":   {environment: "graphql", want: &graphql.Client{}},
		"whatever the case":             {settings: map[string]string{"backend": "GraphQL"}, want: &graphql.Client{}},
		"configured over environment":   {environment: "graphql", settings: map[string]string{"backend": "flowctl", "flowctl_path": flowctlPath}, want: &flowctl.Client{}},
		"unsupported environment value": {environment: "rest", wantError: "supported backends are flowctl and graphql"},
	}

	for name, expected := range expectations {
		var values map[string]tftypes.Value = map[string]tftypes.Value{}

		test.Setenv("ESTUARY_BACKEND", expected.environment)

		for attribute, value := range expected.settings {
			values[attribute] = tftypes.NewValue(tftypes.String, value)
		}

		configureResp := configure(context.Background(), values)

		if expected.wantError != "" {
			if diagnostics := configureResp.Diagnostics; !diagnostics.HasError() || !strings.Contains(diagnostics[0].Detail(), expected.wantError) || configureResp.ResourceData != nil {
				test.Errorf("%s: diagnostics = %v, want an error holding %q and no session", name, diagnostics, expected.wantError)
			}

			continue
		}

		session, _ := configureResp.ResourceData.(*catalog.Session)

		if configureResp.Diagnostics.HasError() || session == nil || reflect.TypeOf(session.Backend) != reflect.TypeOf(expected.want) {
			test.Errorf("%s: session = %v (%v), want a %T", name, session, configureResp.Diagnostics, expected.want)
		}
	}
}

func TestConfigureLogsTheBackend(test *testing.T) {
	test.Setenv("FLOW_AUTH_TOKEN", "ambient-token")
	test.Setenv("PATH", "")

	for environment, want := range map[string]string{"": defaultBackend, "GraphQL": graphqlBackend} {
		var output bytes.Buffer

		test.Setenv("ESTUARY_BACKEND", environment)
		configure(tflogtest.RootLogger(context.Background(), &output), nil)

		entries, err := tflogtest.MultilineJSONDecode(&output)

		if err != nil {
			test.Fatal(err)
		}

		if len(entries) != 1 || entries[0]["@level"] != "debug" || entries[0]["backend"] != want {
			test.Errorf("ESTUARY_BACKEND=%q: logs = %v, want one debug entry naming the %s backend", environment, entries, want)
		}
	}
}
