package materializationmysql

import (
	"fmt"
	"testing"

	"github.com/estuary/terraform-provider-estuary/internal/catalog/common/endpoint"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/materialization/mysql"
	"github.com/estuary/terraform-provider-estuary/internal/resources/builder"
	"github.com/estuary/terraform-provider-estuary/internal/resources/resourcetest"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func TestMySQLTablesMatchIgnoringCase(test *testing.T) {
	resourcetest.AssertTablesMatchIgnoringCase[mysql.Config, mysql.Resource](test, New, connector, "../../catalog/materialization/mysql/testdata")
	resourcetest.AssertTablesMatchIgnoringCase[mysql.Config, mysql.Resource](test, NewAurora, auroraConnector, "../../catalog/materialization/mysql/testdata")
	resourcetest.AssertTablesMatchIgnoringCase[mysql.Config, mysql.Resource](test, NewRDS, rdsConnector, "../../catalog/materialization/mysql/testdata")
}

func TestMySQLTablesPairIgnoringCase(test *testing.T) {
	resourcetest.AssertTablesPairIgnoringCase[mysql.Config, mysql.Resource](test, New, connector, "../../catalog/materialization/mysql/testdata")
	resourcetest.AssertTablesPairIgnoringCase[mysql.Config, mysql.Resource](test, NewAurora, auroraConnector, "../../catalog/materialization/mysql/testdata")
	resourcetest.AssertTablesPairIgnoringCase[mysql.Config, mysql.Resource](test, NewRDS, rdsConnector, "../../catalog/materialization/mysql/testdata")
}

func TestMySQLSamplesRoundTrip(test *testing.T) {
	resourcetest.AssertMaterializationSamplesRoundTrip[mysql.Config, mysql.Resource](test, connector, "../../catalog/materialization/mysql/testdata")
}

// secretsLive is a materialization through an SSH tunnel, without bindings, whose image each variant fills in.
const secretsLive string = `
	endpoint:
		connector:
			image: %s
			config:
				address: db.example.com:3306
				user: flow_materialize
				database: analytics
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
	var unverified mysql.Config = mysql.Config{
		Address:  "flow_materialize:hunter2@db.example.com:3306",
		User:     "flow_materialize",
		Password: "hunter2",
		Database: "analytics",
		NetworkTunnel: &endpoint.NetworkTunnel{SSHForwarding: &endpoint.SSHForwarding{
			SSHEndpoint: "ssh://ec2-user@bastion.example.com:22",
			PrivateKey:  "-----BEGIN OPENSSH PRIVATE KEY-----\nhunter2\n-----END OPENSSH PRIVATE KEY-----",
		}},
	}

	var tunnelPassword mysql.Config = mysql.Config{
		Address:  "db.example.com:3306",
		User:     "flow_materialize",
		Password: "hunter2",
		Database: "analytics",
		NetworkTunnel: &endpoint.NetworkTunnel{SSHForwarding: &endpoint.SSHForwarding{
			SSHEndpoint:             "ssh://ec2-user:hunter2@bastion.example.com:22",
			PrivateKey:              "-----BEGIN OPENSSH PRIVATE KEY-----\nhunter2\n-----END OPENSSH PRIVATE KEY-----",
			SkipHostKeyVerification: true,
		}},
	}

	for _, variant := range variants {
		entry := resourcetest.NewMaterialization[mysql.Config, mysql.Resource](test, variant.Factory, variant.Connector, fmt.Sprintf(secretsLive, variant.Connector.Image))

		var state tftypes.Value = entry.ImportState(test, "acmeCo/shop/"+variant.Connector.ConnectorName, false)

		entry.AssertDiagnosticsHideSecrets(test, "acmeCo/shop", builder.MaterializationSpec[mysql.Config, mysql.Resource]{
			Endpoint: endpoint.ConnectorSpec[mysql.Config]{Connector: endpoint.Connector[mysql.Config]{Image: variant.Connector.Image, Config: unverified}},
		}, state, "hunter2", "Invalid configuration", "Credentials in connection string", "Secret changed")

		entry.AssertDiagnosticsHideSecrets(test, "acmeCo/shop", builder.MaterializationSpec[mysql.Config, mysql.Resource]{
			Endpoint: endpoint.ConnectorSpec[mysql.Config]{Connector: endpoint.Connector[mysql.Config]{Image: variant.Connector.Image, Config: tunnelPassword}},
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
	var samples map[string]builder.MaterializationSpec[mysql.Config, mysql.Resource] = resourcetest.MaterializationSamples[builder.MaterializationSpec[mysql.Config, mysql.Resource]](test, "../../catalog/materialization/mysql/testdata")

	for _, variant := range variants {
		resourcetest.NewMaterialization[mysql.Config, mysql.Resource](test, variant.Factory, variant.Connector, fmt.Sprintf(secretsLive, variant.Connector.Image)).AssertHostKeyRule(test, samples)
	}
}
