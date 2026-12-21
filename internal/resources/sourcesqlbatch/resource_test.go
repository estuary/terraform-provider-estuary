package sourcesqlbatch

import (
	"reflect"
	"testing"

	"github.com/estuary/terraform-provider-estuary/internal/catalog"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/capture"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/capture/mysqlbatch"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/capture/redshiftbatch"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/capture/sqlbatch"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/common/endpoint"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/common/sslmode"
	"github.com/estuary/terraform-provider-estuary/internal/resources/builder"
	"github.com/estuary/terraform-provider-estuary/internal/resources/resourcetest"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// sqlBatchLiveBindings are the bindings of a batch SQL capture as discovery and the dashboard publish them: a table
// with a cursor, a full-refresh table with its own schedule, and a custom query, with their resource paths.
const sqlBatchLiveBindings string = `
	bindings:
		- resource:
				_meta:
					path: [orders]
				name: orders
				schema: shop
				table: orders
				cursor: [updated_at]
			target: acmeCo/shop/orders
			backfill: 1
		- resource:
				_meta:
					path: [countries]
				name: countries
				schema: shop
				table: countries
				poll: daily at 02:00Z
			target: acmeCo/shop/countries
		- resource:
				_meta:
					path: [revenue_by_day]
				name: revenue_by_day
				cursor: [day]
				template: SELECT day, SUM(total) AS revenue FROM shop.orders GROUP BY day
			target: acmeCo/shop/revenue_by_day
	shards:
		flags:
			enable-runtime-v2: "true"
	expectPubId: "11:22:33:44:55:66:77:88"
`

// mysqlBatchLive is a MySQL batch capture as the dashboard publishes it: a sealed password and explicit defaults.
const mysqlBatchLive string = `
	autoDiscover:
		addNewBindings: true
		evolveIncompatibleCollections: true
	endpoint:
		connector:
			image: ghcr.io/estuary/source-mysql-batch:v1
			config:
				address: mysql.example.com:3306
				user: flow_capture
				password_sops: ENC[AES256_GCM,data:abc,type:str]
				advanced:
					poll: 6h
					discover_schemas: []
					discover_views: false
					sslmode: required
				sops:
					gcp_kms:
						- resource_id: projects/example/locations/us-central1/keyRings/example/cryptoKeys/example
							created_at: "2026-01-01T00:00:00Z"
							enc: <encrypted>
					lastmodified: "2026-01-01T00:00:00Z"
					mac: ENC[AES256_GCM,data:def,type:str]
					encrypted_suffix: _sops
					version: 3.9.1
` + sqlBatchLiveBindings

// redshiftBatchLive is a Redshift batch capture as the dashboard publishes it: a sealed password and its database.
const redshiftBatchLive string = `
	autoDiscover:
		addNewBindings: true
		evolveIncompatibleCollections: true
	endpoint:
		connector:
			image: ghcr.io/estuary/source-redshift-batch:v1
			config:
				address: acme.abc123.us-east-1.redshift.amazonaws.com:5439
				user: flow_capture
				password_sops: ENC[AES256_GCM,data:abc,type:str]
				database: analytics
				advanced:
					discover_views: true
				sops:
					mac: ENC[AES256_GCM,data:def,type:str]
					encrypted_suffix: _sops
					version: 3.9.1
` + sqlBatchLiveBindings

// redshiftBatchTunnelLive is a Redshift batch capture connecting through an SSH tunnel, with the sealed private key
// of the tunnel and the host keys of its server.
const redshiftBatchTunnelLive string = `
	endpoint:
		connector:
			image: ghcr.io/estuary/source-redshift-batch:v1
			config:
				address: acme.abc123.us-east-1.redshift.amazonaws.com:5439
				user: flow_capture
				password_sops: ENC[AES256_GCM,data:abc,type:str]
				database: analytics
				networkTunnel:
					sshForwarding:
						sshEndpoint: ssh://ec2-user@bastion.example.com:22
						privateKey_sops: ENC[AES256_GCM,data:ghi,type:str]
						knownHosts: bastion.example.com ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAICgvE6rQYkfQGXKCdDuM5E0v1DG4uDzGqizWTZBE/9QX
				sops:
					mac: ENC[AES256_GCM,data:def,type:str]
					encrypted_suffix: _sops
					version: 3.9.1
	bindings:
		- resource:
				_meta:
					path: [orders]
				name: orders
				schema: shop
				table: orders
			target: acmeCo/shop/orders
	expectPubId: "11:22:33:44:55:66:77:88"
`

// sqlBatchBindings declares the bindings of sqlBatchLiveBindings.
var sqlBatchBindings []capture.Binding[sqlbatch.Resource] = []capture.Binding[sqlbatch.Resource]{
	{Resource: sqlbatch.Resource{Name: "orders", Schema: "shop", Table: "orders", Cursor: []string{"updated_at"}}, Target: "acmeCo/shop/orders"},
	{Resource: sqlbatch.Resource{Name: "countries", Schema: "shop", Table: "countries", Poll: "daily at 02:00Z"}, Target: "acmeCo/shop/countries"},
	{Resource: sqlbatch.Resource{Name: "revenue_by_day", Cursor: []string{"day"}, Template: "SELECT day, SUM(total) AS revenue FROM shop.orders GROUP BY day"}, Target: "acmeCo/shop/revenue_by_day"},
}

func sqlBatchSpec[C any](image string, discovers bool, config C, bindings ...capture.Binding[sqlbatch.Resource]) builder.CaptureSpec[C, sqlbatch.Resource] {
	var spec builder.CaptureSpec[C, sqlbatch.Resource] = builder.CaptureSpec[C, sqlbatch.Resource]{
		Endpoint: endpoint.ConnectorSpec[C]{Connector: endpoint.Connector[C]{Image: image, Config: config}},
		Bindings: bindings,
	}

	if discovers {
		spec.AutoDiscover = &capture.AutoDiscover{AddNewBindings: true, EvolveIncompatibleCollections: true}
	}

	return spec
}

func TestSQLBatchSamplesRoundTrip(test *testing.T) {
	resourcetest.AssertCaptureSamplesRoundTrip[mysqlbatch.Config, mysqlbatch.Resource](test, mysql, "../../catalog/capture/mysqlbatch/testdata")
	resourcetest.AssertCaptureSamplesRoundTrip[redshiftbatch.Config, redshiftbatch.Resource](test, redshift, "../../catalog/capture/redshiftbatch/testdata")
}

func TestMySQLBatchImportPlansNoChanges(test *testing.T) {
	var config mysqlbatch.Config = mysqlbatch.Config{
		Connection: sqlbatch.Connection{Address: "mysql.example.com:3306", User: "flow_capture"},
		Advanced: &mysqlbatch.Advanced{
			Advanced: sqlbatch.Advanced{Poll: "6h"},
			MySQLTLS: sslmode.MySQLTLS{SSLMode: sslmode.MySQLRequired},
		},
	}

	entry := resourcetest.NewCapture[mysqlbatch.Config, mysqlbatch.Resource](test, NewMySQL, mysql, mysqlBatchLive)

	var state tftypes.Value = entry.ImportState(test, "acmeCo/shop/source-mysql-batch", false)

	entry.AssertPlansNoChanges(test, "acmeCo/shop", sqlBatchSpec(mysqlbatch.Image, true, config), state)
	entry.AssertAppliesWithoutPublishing(test, "acmeCo/shop", sqlBatchSpec(mysqlbatch.Image, true, config, sqlBatchBindings...), state)
}

func TestRedshiftBatchImportPlansNoChanges(test *testing.T) {
	var config redshiftbatch.Config = redshiftbatch.Config{
		Connection: sqlbatch.Connection{Address: "acme.abc123.us-east-1.redshift.amazonaws.com:5439", User: "flow_capture"},
		Database:   "analytics",
		Advanced:   &redshiftbatch.Advanced{Advanced: sqlbatch.Advanced{DiscoverViews: true}},
	}

	entry := resourcetest.NewCapture[redshiftbatch.Config, redshiftbatch.Resource](test, NewRedshift, redshift, redshiftBatchLive)

	var state tftypes.Value = entry.ImportState(test, "acmeCo/shop/source-redshift-batch", false)

	entry.AssertPlansNoChanges(test, "acmeCo/shop", sqlBatchSpec(redshiftbatch.Image, true, config), state)
	entry.AssertAppliesWithoutPublishing(test, "acmeCo/shop", sqlBatchSpec(redshiftbatch.Image, true, config, sqlBatchBindings...), state)
}

// The private key of the shared SSH tunnel block is a required attribute, so a capture behind a tunnel can't leave
// its secrets out: the first plan after the import shows their hashes, and the apply publishes the endpoint with the
// configured secrets, leaving the bindings as they are live.
func TestSQLBatchImportBehindAnSSHTunnelPlansOnlyItsSecrets(test *testing.T) {
	var config redshiftbatch.Config = redshiftbatch.Config{
		Connection: sqlbatch.Connection{Address: "acme.abc123.us-east-1.redshift.amazonaws.com:5439", User: "flow_capture", Password: "<secret>"},
		Database:   "analytics",
		NetworkTunnel: &endpoint.NetworkTunnel{SSHForwarding: &endpoint.SSHForwarding{
			SSHEndpoint: "ssh://ec2-user@bastion.example.com:22",
			PrivateKey:  "<private-key>",
			KnownHosts:  "bastion.example.com ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAICgvE6rQYkfQGXKCdDuM5E0v1DG4uDzGqizWTZBE/9QX",
		}},
	}

	entry := resourcetest.NewCapture[redshiftbatch.Config, redshiftbatch.Resource](test, NewRedshift, redshift, redshiftBatchTunnelLive)

	var state tftypes.Value = entry.ImportState(test, "acmeCo/shop/source-redshift-batch", false)

	entry.AssertPlansOnlySecretHashes(test, "acmeCo/shop", sqlBatchSpec(redshiftbatch.Image, false, config), state,
		resourcetest.ConfigPath("password"),
		resourcetest.ConfigPath("network_tunnel", "ssh_forwarding", "private_key"),
	)

	var live []any = catalog.Bindings(entry.Backend.Live)

	published, _ := entry.Apply(test, "acmeCo/shop", sqlBatchSpec(redshiftbatch.Image, false, config, capture.Binding[sqlbatch.Resource]{
		Resource: sqlbatch.Resource{Name: "orders", Schema: "shop", Table: "orders"},
		Target:   "acmeCo/shop/orders",
	}), state)

	if published == nil || !reflect.DeepEqual(catalog.Bindings(published), live) {
		test.Errorf("published bindings = %v, want the live ones, %v", catalog.Bindings(published), live)
	}
}

func TestSQLBatchSecretsAreWriteOnly(test *testing.T) {
	var tunnel *endpoint.NetworkTunnel = &endpoint.NetworkTunnel{SSHForwarding: &endpoint.SSHForwarding{
		SSHEndpoint: "ssh://ec2-user@bastion.example.com:22",
		PrivateKey:  "<private-key>",
	}}

	mysqlEntry := resourcetest.NewCapture[mysqlbatch.Config, mysqlbatch.Resource](test, NewMySQL, mysql, "")

	mysqlEntry.AssertWriteOnly(test, "shop", sqlBatchSpec(mysqlbatch.Image, false, mysqlbatch.Config{
		Connection:    sqlbatch.Connection{Address: "mysql.example.com:3306", User: "flow_capture", Password: "<secret>"},
		NetworkTunnel: tunnel,
		Advanced: &mysqlbatch.Advanced{MySQLTLS: sslmode.MySQLTLS{
			SSLMode:       sslmode.MySQLVerifyCA,
			SSLServerCA:   "<server-ca>",
			SSLClientCert: "<client-cert>",
			SSLClientKey:  "<client-key>",
		}},
	}),
		resourcetest.ConfigPath("password"),
		resourcetest.ConfigPath("network_tunnel", "ssh_forwarding", "private_key"),
		resourcetest.ConfigPath("advanced", "ssl_server_ca"),
		resourcetest.ConfigPath("advanced", "ssl_client_cert"),
		resourcetest.ConfigPath("advanced", "ssl_client_key"),
	)

	redshiftEntry := resourcetest.NewCapture[redshiftbatch.Config, redshiftbatch.Resource](test, NewRedshift, redshift, "")

	redshiftEntry.AssertWriteOnly(test, "shop", sqlBatchSpec(redshiftbatch.Image, false, redshiftbatch.Config{
		Connection:    sqlbatch.Connection{Address: "acme.abc123.us-east-1.redshift.amazonaws.com:5439", User: "flow_capture", Password: "<secret>"},
		Database:      "analytics",
		NetworkTunnel: tunnel,
	}),
		resourcetest.ConfigPath("password"),
		resourcetest.ConfigPath("network_tunnel", "ssh_forwarding", "private_key"),
	)
}

// mysqlSecretsLive is a capture through an SSH tunnel, without bindings.
const mysqlSecretsLive string = `
	endpoint:
		connector:
			image: ghcr.io/estuary/source-mysql-batch:v1
			config:
				address: db.example.com:3306
				user: flow_capture
				networkTunnel:
					sshForwarding:
						sshEndpoint: ssh://ec2-user@bastion.example.com:22
						skipHostKeyVerification: true
	bindings: []
	expectPubId: "11:22:33:44:55:66:77:88"
`

// TestMySQLDiagnosticsHideSecrets checks that no diagnostic quotes a secret or names an attribute whose source holds
// one, which Terraform would print.
func TestMySQLDiagnosticsHideSecrets(test *testing.T) {
	var unverified mysqlbatch.Config = mysqlbatch.Config{
		Connection: sqlbatch.Connection{Address: "flow_capture:hunter2@db.example.com:3306", User: "flow_capture"},
		NetworkTunnel: &endpoint.NetworkTunnel{SSHForwarding: &endpoint.SSHForwarding{
			SSHEndpoint: "ssh://ec2-user@bastion.example.com:22",
			PrivateKey:  "-----BEGIN OPENSSH PRIVATE KEY-----\nhunter2\n-----END OPENSSH PRIVATE KEY-----",
		}},
	}

	var tunnelPassword mysqlbatch.Config = mysqlbatch.Config{
		Connection: sqlbatch.Connection{Address: "db.example.com:3306", User: "flow_capture", Password: "hunter2"},
		NetworkTunnel: &endpoint.NetworkTunnel{SSHForwarding: &endpoint.SSHForwarding{
			SSHEndpoint:             "ssh://ec2-user:hunter2@bastion.example.com:22",
			PrivateKey:              "-----BEGIN OPENSSH PRIVATE KEY-----\nhunter2\n-----END OPENSSH PRIVATE KEY-----",
			SkipHostKeyVerification: true,
		}},
	}

	entry := resourcetest.NewCapture[mysqlbatch.Config, mysqlbatch.Resource](test, NewMySQL, mysql, mysqlSecretsLive)

	var state tftypes.Value = entry.ImportState(test, "acmeCo/shop/source-mysql-batch", false)

	entry.AssertDiagnosticsHideSecrets(test, "acmeCo/shop", builder.CaptureSpec[mysqlbatch.Config, mysqlbatch.Resource]{
		Endpoint: endpoint.ConnectorSpec[mysqlbatch.Config]{Connector: endpoint.Connector[mysqlbatch.Config]{Image: mysqlbatch.Image, Config: unverified}},
	}, state, "hunter2", "Invalid configuration", "Credentials in connection string", "Secret changed", "Secret removed")

	entry.AssertDiagnosticsHideSecrets(test, "acmeCo/shop", builder.CaptureSpec[mysqlbatch.Config, mysqlbatch.Resource]{
		Endpoint: endpoint.ConnectorSpec[mysqlbatch.Config]{Connector: endpoint.Connector[mysqlbatch.Config]{Image: mysqlbatch.Image, Config: tunnelPassword}},
	}, state, "hunter2", "Password in connection string", "Secret changed")
}

// redshiftSecretsLive is a capture through an SSH tunnel, without bindings.
const redshiftSecretsLive string = `
	endpoint:
		connector:
			image: ghcr.io/estuary/source-redshift-batch:v1
			config:
				address: db.example.com:5439
				user: flow_capture
				database: dev
				networkTunnel:
					sshForwarding:
						sshEndpoint: ssh://ec2-user@bastion.example.com:22
						skipHostKeyVerification: true
	bindings: []
	expectPubId: "11:22:33:44:55:66:77:88"
`

// TestRedshiftDiagnosticsHideSecrets checks that no diagnostic quotes a secret or names an attribute whose source holds
// one, which Terraform would print.
func TestRedshiftDiagnosticsHideSecrets(test *testing.T) {
	var unverified redshiftbatch.Config = redshiftbatch.Config{
		Connection: sqlbatch.Connection{Address: "flow_capture:hunter2@db.example.com:5439", User: "flow_capture"},
		Database:   "dev",
		NetworkTunnel: &endpoint.NetworkTunnel{SSHForwarding: &endpoint.SSHForwarding{
			SSHEndpoint: "ssh://ec2-user@bastion.example.com:22",
			PrivateKey:  "-----BEGIN OPENSSH PRIVATE KEY-----\nhunter2\n-----END OPENSSH PRIVATE KEY-----",
		}},
	}

	var tunnelPassword redshiftbatch.Config = redshiftbatch.Config{
		Connection: sqlbatch.Connection{Address: "db.example.com:5439", User: "flow_capture", Password: "hunter2"},
		Database:   "dev",
		NetworkTunnel: &endpoint.NetworkTunnel{SSHForwarding: &endpoint.SSHForwarding{
			SSHEndpoint:             "ssh://ec2-user:hunter2@bastion.example.com:22",
			PrivateKey:              "-----BEGIN OPENSSH PRIVATE KEY-----\nhunter2\n-----END OPENSSH PRIVATE KEY-----",
			SkipHostKeyVerification: true,
		}},
	}

	entry := resourcetest.NewCapture[redshiftbatch.Config, redshiftbatch.Resource](test, NewRedshift, redshift, redshiftSecretsLive)

	var state tftypes.Value = entry.ImportState(test, "acmeCo/shop/source-redshift-batch", false)

	entry.AssertDiagnosticsHideSecrets(test, "acmeCo/shop", builder.CaptureSpec[redshiftbatch.Config, redshiftbatch.Resource]{
		Endpoint: endpoint.ConnectorSpec[redshiftbatch.Config]{Connector: endpoint.Connector[redshiftbatch.Config]{Image: redshiftbatch.Image, Config: unverified}},
	}, state, "hunter2", "Invalid configuration", "Credentials in connection string", "Secret changed", "Secret removed")

	entry.AssertDiagnosticsHideSecrets(test, "acmeCo/shop", builder.CaptureSpec[redshiftbatch.Config, redshiftbatch.Resource]{
		Endpoint: endpoint.ConnectorSpec[redshiftbatch.Config]{Connector: endpoint.Connector[redshiftbatch.Config]{Image: redshiftbatch.Image, Config: tunnelPassword}},
	}, state, "hunter2", "Password in connection string", "Secret changed")
}

// TestHostKeyRule checks the SSH host key rule on the tunnel of each sample.
func TestHostKeyRule(test *testing.T) {
	var mysqlSamples map[string]builder.CaptureSpec[mysqlbatch.Config, mysqlbatch.Resource] = resourcetest.CaptureSamples[builder.CaptureSpec[mysqlbatch.Config, mysqlbatch.Resource]](test, "../../catalog/capture/mysqlbatch/testdata")
	var redshiftSamples map[string]builder.CaptureSpec[redshiftbatch.Config, redshiftbatch.Resource] = resourcetest.CaptureSamples[builder.CaptureSpec[redshiftbatch.Config, redshiftbatch.Resource]](test, "../../catalog/capture/redshiftbatch/testdata")

	resourcetest.NewCapture[mysqlbatch.Config, mysqlbatch.Resource](test, NewMySQL, mysql, mysqlSecretsLive).AssertHostKeyRule(test, mysqlSamples)
	resourcetest.NewCapture[redshiftbatch.Config, redshiftbatch.Resource](test, NewRedshift, redshift, redshiftSecretsLive).AssertHostKeyRule(test, redshiftSamples)
}
