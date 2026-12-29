package mysql

import (
	"strings"
	"testing"

	"github.com/estuary/terraform-provider-estuary/internal/catalog/common/sslmode"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/materialization"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/spectest"
)

func TestSpec(test *testing.T) {
	spectest.RunMaterializationSuite[Spec](test, spectest.Connector{Image: ImageMySQL, Name: ConnectorNameMySQL}, spectest.Connector{Image: ImageAmazonAurora, Name: ConnectorNameAmazonAurora}, spectest.Connector{Image: ImageAmazonRDS, Name: ConnectorNameAmazonRDS})
}

func TestSchemaConformance(test *testing.T) {
	spectest.AssertConformsToSchema[Config, Resource](test)
}

func TestEnumTagsMatchLists(test *testing.T) {
	spectest.AssertEnumTags[Spec](test, sslmode.MySQLModes, materialization.DBTJobTriggerModes, materialization.OnIncompatibleSchemaChanges, materialization.TargetNamingStrategies)
}

func TestSampleVariants(test *testing.T) {
	var specs map[string]Spec = spectest.DecodeMaterializations[Spec](test, "testdata/variants.yaml")

	expectations := map[string]struct {
		image        string
		sslMode      sslmode.MySQL
		timezone     string
		sshTunnel    bool
		skipHostKeys bool
	}{
		"acmeCo/mysql/password":     {ImageMySQL, "", "", false, false},
		"acmeCo/mysql/verify-ca":    {ImageMySQL, sslmode.MySQLVerifyCA, "", false, false},
		"acmeCo/mysql/ssh-tunnel":   {ImageMySQL, "", "", true, true},
		"acmeCo/aurora/mysql-tls":   {ImageAmazonAurora, sslmode.MySQLRequired, "", false, false},
		"acmeCo/rds/mysql-password": {ImageAmazonRDS, "", "", false, false},
		"acmeCo/rds/mysql-timezone": {ImageAmazonRDS, "", "America/New_York", false, false},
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

			if spec.Endpoint.Connector.Image != expected.image {
				test.Errorf("image = %q, want %q", spec.Endpoint.Connector.Image, expected.image)
			}

			var sslMode sslmode.MySQL

			if config.Advanced != nil {
				sslMode = config.Advanced.SSLMode
			}

			if config.User != "flow_materialize" || config.Password != "<secret>" || config.Database != "analytics" {
				test.Errorf("user = %q, password = %q, database = %q", config.User, config.Password, config.Database)
			}

			if sslMode != expected.sslMode || config.Timezone != expected.timezone {
				test.Errorf("sslmode = %q, timezone = %q, want %q and %q", sslMode, config.Timezone, expected.sslMode, expected.timezone)
			}

			if (config.NetworkTunnel != nil) != expected.sshTunnel {
				test.Errorf("networkTunnel = %+v, want present = %v", config.NetworkTunnel, expected.sshTunnel)
			}

			if config.NetworkTunnel != nil && config.NetworkTunnel.SSHForwarding.SkipHostKeyVerification != expected.skipHostKeys {
				test.Errorf("skipHostKeyVerification = %v, want %v", config.NetworkTunnel.SSHForwarding.SkipHostKeyVerification, expected.skipHostKeys)
			}
		})
	}
}

func TestSampleFullSpec(test *testing.T) {
	var specs map[string]Spec = spectest.DecodeMaterializations[Spec](test, "testdata/full.yaml")

	var config Config = specs["acmeCo/analytics/materialize-mysql"].Endpoint.Connector.Config

	if config.Timezone != "+00:00" || !config.HardDelete {
		test.Errorf("timezone = %q, hardDelete = %v", config.Timezone, config.HardDelete)
	}

	if config.DBTJobTrigger == nil || config.DBTJobTrigger.Mode != materialization.DBTJobTriggerModeIgnore {
		test.Errorf("dbt_job_trigger = %+v, want ignore mode", config.DBTJobTrigger)
	}

	if config.Advanced == nil || config.Advanced.SSLMode != sslmode.MySQLVerifyIdentity || !config.Advanced.NoFlowDocument {
		test.Fatalf("advanced = %+v, want verify_identity without the flow document", config.Advanced)
	}

	for field, value := range map[string]string{"ssl_server_ca": config.Advanced.SSLServerCA, "ssl_client_cert": config.Advanced.SSLClientCert, "ssl_client_key": config.Advanced.SSLClientKey} {
		if !strings.HasPrefix(value, "-----BEGIN ") {
			test.Errorf("%s = %q, want a multiline PEM block", field, value)
		}
	}
}

func TestSampleBindings(test *testing.T) {
	var specs map[string]Spec = spectest.DecodeMaterializations[Spec](test, "testdata/full.yaml")

	var bindings []Binding = specs["acmeCo/analytics/materialize-mysql"].Bindings

	spectest.AssertMaterializationResources(test, bindings, []Resource{
		{Table: "orders"},
		{Table: "customers", AdditionalTableCreateSQL: "CREATE INDEX customers_email ON customers (email);"},
		{Table: "events", DeltaUpdates: true},
	})
}

func TestSamplesFollowConnectorRules(test *testing.T) {
	var sslModes *spectest.EnumSamples[sslmode.MySQL] = spectest.NewEnumSamples(test, "sslmode", sslmode.MySQLModes)

	for _, file := range spectest.SampleFiles(test) {
		var specs map[string]Spec = spectest.DecodeMaterializations[Spec](test, file)

		for name, spec := range specs {
			var config Config = spec.Endpoint.Connector.Config

			if config.Address == "" || config.User == "" || config.Password == "" || config.Database == "" {
				test.Errorf("%s: address, user, password and database are all required", name)
			}

			if config.Advanced == nil {
				continue
			}

			var sslMode sslmode.MySQL = config.Advanced.SSLMode

			if sslMode != "" {
				sslModes.Add(name, sslMode)
			}

			if (sslMode == sslmode.MySQLVerifyCA || sslMode == sslmode.MySQLVerifyIdentity) && config.Advanced.SSLServerCA == "" {
				test.Errorf("%s: sslmode %q requires ssl_server_ca", name, sslMode)
			}
		}
	}
}

func TestUnknownKeysAreRejected(test *testing.T) {
	documents := map[string]spectest.UnknownKey{
		"credentials is a MySQL capture field": {
			Key: "credentials",
			Content: `
				materializations:
					acmeCo/mysql/credentials:
						endpoint:
							connector:
								image: ghcr.io/estuary/materialize-mysql:v2
								config:
									address: my-cluster.cluster-123456789.us-east-1.rds.amazonaws.com:3306
									user: flow_materialize
									database: analytics
									credentials:
										auth_type: UserPassword
										password: <secret>
						bindings: []
			`,
		},
		"schema is a PostgreSQL resource field": {
			Key: "schema",
			Content: `
				materializations:
					acmeCo/mysql/schema:
						endpoint:
							connector:
								image: ghcr.io/estuary/materialize-mysql:v2
								config:
									address: my-cluster.cluster-123456789.us-east-1.rds.amazonaws.com:3306
									user: flow_materialize
									password: <secret>
									database: analytics
						bindings:
							- resource:
									table: orders
									schema: crm
								source: acmeCo/orders
			`,
		},
	}

	spectest.AssertUnknownMaterializationKeys[Spec](test, documents)
}
