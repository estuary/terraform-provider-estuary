package clickhouse

import (
	"regexp"
	"slices"
	"testing"

	"github.com/estuary/terraform-provider-estuary/internal/catalog/materialization"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/spectest"
)

func TestSpec(test *testing.T) {
	spectest.RunMaterializationSuite[Spec](test, spectest.Connector{Image: Image, Name: ConnectorName})
}

func TestSchemaConformance(test *testing.T) {
	spectest.AssertConformsToSchema[Config, Resource](test)
}

func TestEnumTagsMatchLists(test *testing.T) {
	spectest.AssertEnumTags[Spec](test, AuthTypes, SSLModes, materialization.OnIncompatibleSchemaChanges, materialization.TargetNamingStrategies)
}

func TestSampleVariants(test *testing.T) {
	var specs map[string]Spec = spectest.DecodeMaterializations[Spec](test, "testdata/variants.yaml")

	expectations := map[string]struct {
		address  string
		sslMode  SSLMode
		bindings []Resource
	}{
		"acmeCo/clickhouse/cloud":       {"123456789.us-east-1.aws.clickhouse.cloud:9440", "", []Resource{{Table: "my_table"}}},
		"acmeCo/clickhouse/self-signed": {"123.4.567.89", SSLModeRequire, []Resource{{Table: "orders"}}},
		"acmeCo/clickhouse/plaintext":   {"123.4.567.89:9000", SSLModeDisable, []Resource{{Table: "events", DeltaUpdates: true, PartitionBy: "toYYYYMM(flow_published_at)"}, {Table: "orders"}}},
	}

	if len(specs) != len(expectations) {
		test.Fatalf("got %d materializations, want %d", len(specs), len(expectations))
	}

	for name, expected := range expectations {
		test.Run(name, func(test *testing.T) {
			spec, found := specs[name]

			if !found {
				test.Fatal("materialization missing from sample")
			}

			var config Config = spec.Endpoint.Connector.Config
			var sslMode SSLMode

			if config.Address != expected.address {
				test.Errorf("address = %q, want %q", config.Address, expected.address)
			}

			if config.Advanced != nil {
				sslMode = config.Advanced.SSLMode
			}

			if sslMode != expected.sslMode {
				test.Errorf("sslmode = %q, want %q", sslMode, expected.sslMode)
			}

			spectest.AssertMaterializationResources(test, spec.Bindings, expected.bindings)
		})
	}
}

func TestSampleFullSpec(test *testing.T) {
	var specs map[string]Spec = spectest.DecodeMaterializations[Spec](test, "testdata/full.yaml")

	var config Config = specs["acmeCo/analytics/materialize-clickhouse"].Endpoint.Connector.Config

	expectedCredentials := Credentials{
		AuthType: AuthTypeUserPassword,
		Username: "flow_materialize",
		Password: "<password>",
	}

	expectedSyncSchedule := materialization.SyncSchedule{
		SyncFrequency:       "5m",
		Timezone:            "America/New_York",
		FastSyncStartTime:   "09:00",
		FastSyncStopTime:    "17:00",
		FastSyncEnabledDays: "M-F",
	}

	expectedAdvanced := Advanced{
		SSLMode:        SSLModeVerifyFull,
		FeatureFlags:   "no_inferred_deletes",
		NoFlowDocument: true,
	}

	if config.Address != "123456789.us-east-1.aws.clickhouse.cloud:9440" || config.Database != "acmeCo_analytics" || !config.HardDelete {
		test.Errorf("address = %q, database = %q, hardDelete = %v", config.Address, config.Database, config.HardDelete)
	}

	if config.Credentials != expectedCredentials {
		test.Errorf("credentials = %+v, want %+v", config.Credentials, expectedCredentials)
	}

	if config.SyncSchedule == nil || *config.SyncSchedule != expectedSyncSchedule {
		test.Errorf("syncSchedule = %+v, want %+v", config.SyncSchedule, expectedSyncSchedule)
	}

	if config.Advanced == nil || *config.Advanced != expectedAdvanced {
		test.Errorf("advanced = %+v, want %+v", config.Advanced, expectedAdvanced)
	}
}

func TestSampleBindings(test *testing.T) {
	var specs map[string]Spec = spectest.DecodeMaterializations[Spec](test, "testdata/full.yaml")

	var bindings []Binding = specs["acmeCo/analytics/materialize-clickhouse"].Bindings

	spectest.AssertMaterializationResources(test, bindings, []Resource{
		{Table: "orders"},
		{Table: "customers", PartitionBy: "toYYYYMM(flow_published_at)"},
		{Table: "events", DeltaUpdates: true, PartitionBy: "toDate(flow_published_at)"},
	})

	if bindings[2].Fields == nil || !slices.Equal(bindings[2].Fields.Exclude, []string{"payload"}) {
		test.Errorf("events fields = %+v, want exclude [payload]", bindings[2].Fields)
	}
}

func TestSamplesFollowConnectorRules(test *testing.T) {
	var address *regexp.Regexp = regexp.MustCompile(`^[^/:@]+(:[0-9]+)?$`)
	var authTypes *spectest.EnumSamples[AuthType] = spectest.NewEnumSamples(test, "auth_type", AuthTypes)
	var sslModes *spectest.EnumSamples[SSLMode] = spectest.NewEnumSamples(test, "sslmode", SSLModes)
	var deltaUpdates map[bool]bool = map[bool]bool{}

	for _, file := range spectest.SampleFiles(test) {
		var specs map[string]Spec = spectest.DecodeMaterializations[Spec](test, file)

		for name, spec := range specs {
			var config Config = spec.Endpoint.Connector.Config

			if !address.MatchString(config.Address) {
				test.Errorf("%s: address %q must be host[:port]", name, config.Address)
			}

			if config.Database == "" {
				test.Errorf("%s: database is required", name)
			}

			authTypes.Add(name, config.Credentials.AuthType)

			if config.Credentials.Username == "" || config.Credentials.Password == "" {
				test.Errorf("%s: user_password credentials need username and password", name)
			}

			if config.Advanced != nil && config.Advanced.SSLMode != "" {
				sslModes.Add(name, config.Advanced.SSLMode)
			}

			for _, binding := range spec.Bindings {
				deltaUpdates[binding.Resource.DeltaUpdates] = true
			}
		}
	}

	authTypes.AssertAllSampled()
	sslModes.AssertAllSampled()

	if !deltaUpdates[true] || !deltaUpdates[false] {
		test.Errorf("delta_updates values sampled = %v, want a delta updates binding and a standard one", deltaUpdates)
	}
}

func TestUnknownKeysAreRejected(test *testing.T) {
	documents := map[string]spectest.UnknownKey{
		"dbt_job_trigger is not a ClickHouse option": {
			Key: "dbt_job_trigger",
			Content: `
				materializations:
					acmeCo/clickhouse/dbt:
						endpoint:
							connector:
								image: ghcr.io/estuary/materialize-clickhouse:v1
								config:
									address: 123456789.us-east-1.aws.clickhouse.cloud
									database: default
									credentials:
										auth_type: user_password
										username: flow_materialize
										password: <password>
									dbt_job_trigger:
										job_id: "12345"
										account_id: "67890"
										api_key: <dbt-api-key>
						bindings: []
			`,
		},
		"schema is not a ClickHouse resource field": {
			Key: "schema",
			Content: `
				materializations:
					acmeCo/clickhouse/schema:
						endpoint:
							connector:
								image: ghcr.io/estuary/materialize-clickhouse:v1
								config:
									address: 123456789.us-east-1.aws.clickhouse.cloud
									database: default
									credentials:
										auth_type: user_password
										username: flow_materialize
										password: <password>
						bindings:
							- resource:
									table: orders
									schema: analytics
								source: acmeCo/orders
			`,
		},
	}

	spectest.AssertUnknownMaterializationKeys[Spec](test, documents)
}
