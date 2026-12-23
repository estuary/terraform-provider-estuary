package materializationpostgres

import (
	"fmt"
	"testing"

	"github.com/estuary/terraform-provider-estuary/internal/catalog/common/endpoint"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/materialization/postgres"
	"github.com/estuary/terraform-provider-estuary/internal/resources/builder"
	"github.com/estuary/terraform-provider-estuary/internal/resources/resourcetest"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func TestPostgresTablesMatchIgnoringCase(test *testing.T) {
	resourcetest.AssertTablesMatchIgnoringCase[postgres.Config, postgres.Resource](test, New, connector, "../../catalog/materialization/postgres/testdata")
	resourcetest.AssertTablesMatchIgnoringCase[postgres.Config, postgres.Resource](test, NewAurora, auroraConnector, "../../catalog/materialization/postgres/testdata")
	resourcetest.AssertTablesMatchIgnoringCase[postgres.Config, postgres.Resource](test, NewRDS, rdsConnector, "../../catalog/materialization/postgres/testdata")
}

func TestPostgresTablesPairIgnoringCase(test *testing.T) {
	resourcetest.AssertTablesPairIgnoringCase[postgres.Config, postgres.Resource](test, New, connector, "../../catalog/materialization/postgres/testdata")
	resourcetest.AssertTablesPairIgnoringCase[postgres.Config, postgres.Resource](test, NewAurora, auroraConnector, "../../catalog/materialization/postgres/testdata")
	resourcetest.AssertTablesPairIgnoringCase[postgres.Config, postgres.Resource](test, NewRDS, rdsConnector, "../../catalog/materialization/postgres/testdata")
}

func TestPostgresSamplesRoundTrip(test *testing.T) {
	resourcetest.AssertMaterializationSamplesRoundTrip[postgres.Config, postgres.Resource](test, connector, "../../catalog/materialization/postgres/testdata")
}

// secretsLive is a materialization through an SSH tunnel, without bindings, whose image each variant fills in.
const secretsLive string = `
	endpoint:
		connector:
			image: %s
			config:
				address: db.example.com:5432
				user: flow_materialize
				networkTunnel:
					sshForwarding:
						sshEndpoint: ssh://ec2-user@bastion.example.com:22
						skipHostKeyVerification: true
	bindings: []
	expectPubId: "11:22:33:44:55:66:77:88"
`

// TestDiagnosticsHideSecrets checks that no diagnostic quotes a secret or names an attribute whose source holds
// one, which Terraform would print.
func TestDiagnosticsHideSecrets(test *testing.T) {
	var unverified postgres.Config = postgres.Config{
		Address: "flow_materialize:hunter2@db.example.com:5432",
		User:    "flow_materialize",
		NetworkTunnel: &endpoint.NetworkTunnel{SSHForwarding: &endpoint.SSHForwarding{
			SSHEndpoint: "ssh://ec2-user@bastion.example.com:22",
			PrivateKey:  "-----BEGIN OPENSSH PRIVATE KEY-----\nhunter2\n-----END OPENSSH PRIVATE KEY-----",
		}},
	}

	var tunnelPassword postgres.Config = postgres.Config{
		Address:  "db.example.com:5432",
		User:     "flow_materialize",
		Password: "hunter2",
		NetworkTunnel: &endpoint.NetworkTunnel{SSHForwarding: &endpoint.SSHForwarding{
			SSHEndpoint:             "ssh://ec2-user:hunter2@bastion.example.com:22",
			PrivateKey:              "-----BEGIN OPENSSH PRIVATE KEY-----\nhunter2\n-----END OPENSSH PRIVATE KEY-----",
			SkipHostKeyVerification: true,
		}},
	}

	for _, variant := range variants {
		entry := resourcetest.NewMaterialization[postgres.Config, postgres.Resource](test, variant.Factory, variant.Connector, fmt.Sprintf(secretsLive, variant.Connector.Image))

		var state tftypes.Value = entry.ImportState(test, "acmeCo/shop/"+variant.Connector.ConnectorName, false)

		entry.AssertDiagnosticsHideSecrets(test, "acmeCo/shop", builder.MaterializationSpec[postgres.Config, postgres.Resource]{
			Endpoint: endpoint.ConnectorSpec[postgres.Config]{Connector: endpoint.Connector[postgres.Config]{Image: variant.Connector.Image, Config: unverified}},
		}, state, "hunter2", "Invalid configuration", "Credentials in connection string", "Secret changed", "Secret removed")

		entry.AssertDiagnosticsHideSecrets(test, "acmeCo/shop", builder.MaterializationSpec[postgres.Config, postgres.Resource]{
			Endpoint: endpoint.ConnectorSpec[postgres.Config]{Connector: endpoint.Connector[postgres.Config]{Image: variant.Connector.Image, Config: tunnelPassword}},
		}, state, "hunter2", "Password in connection string", "Secret changed")
	}
}

// variants are the resources of the connector, one per image.
var variants []resourcetest.Variant = []resourcetest.Variant{
	{Factory: New, Connector: connector},
	{Factory: NewAurora, Connector: auroraConnector},
	{Factory: NewRDS, Connector: rdsConnector},
}

// TestHostKeyRule checks the SSH host key rule on the tunnel of each sample, for every variant.
func TestHostKeyRule(test *testing.T) {
	var samples map[string]builder.MaterializationSpec[postgres.Config, postgres.Resource] = resourcetest.MaterializationSamples[builder.MaterializationSpec[postgres.Config, postgres.Resource]](test, "../../catalog/materialization/postgres/testdata")

	for _, variant := range variants {
		resourcetest.NewMaterialization[postgres.Config, postgres.Resource](test, variant.Factory, variant.Connector, fmt.Sprintf(secretsLive, variant.Connector.Image)).AssertHostKeyRule(test, samples)
	}
}
