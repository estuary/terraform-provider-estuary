package sourcemysql

import (
	"fmt"
	"testing"

	"github.com/estuary/terraform-provider-estuary/internal/catalog/capture/mysql"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/common/endpoint"
	"github.com/estuary/terraform-provider-estuary/internal/resources/builder"
	"github.com/estuary/terraform-provider-estuary/internal/resources/resourcetest"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func TestMySQLSamplesRoundTrip(test *testing.T) {
	resourcetest.AssertCaptureSamplesRoundTrip[mysql.Config, mysql.Resource](test, self, "../../catalog/capture/mysql/testdata")
}

// secretsLive is a capture through an SSH tunnel, without bindings, whose image each variant fills in.
const secretsLive string = `
	endpoint:
		connector:
			image: %s
			config:
				address: db.example.com:3306
				user: flow_capture
				historyMode: false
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
		Address: "flow_capture:hunter2@db.example.com:3306",
		User:    "flow_capture",
		NetworkTunnel: &endpoint.NetworkTunnel{SSHForwarding: &endpoint.SSHForwarding{
			SSHEndpoint: "ssh://ec2-user@bastion.example.com:22",
			PrivateKey:  "-----BEGIN OPENSSH PRIVATE KEY-----\nhunter2\n-----END OPENSSH PRIVATE KEY-----",
		}},
	}

	var tunnelPassword mysql.Config = mysql.Config{
		Address:  "db.example.com:3306",
		User:     "flow_capture",
		Password: "hunter2",
		NetworkTunnel: &endpoint.NetworkTunnel{SSHForwarding: &endpoint.SSHForwarding{
			SSHEndpoint:             "ssh://ec2-user:hunter2@bastion.example.com:22",
			PrivateKey:              "-----BEGIN OPENSSH PRIVATE KEY-----\nhunter2\n-----END OPENSSH PRIVATE KEY-----",
			SkipHostKeyVerification: true,
		}},
	}

	for _, variant := range variants {
		entry := resourcetest.NewCapture[mysql.Config, mysql.Resource](test, variant.Factory, variant.Connector, fmt.Sprintf(secretsLive, variant.Connector.Image))

		var state tftypes.Value = entry.ImportState(test, "acmeCo/shop/"+variant.Connector.ConnectorName, false)

		entry.AssertDiagnosticsHideSecrets(test, "acmeCo/shop", builder.CaptureSpec[mysql.Config, mysql.Resource]{
			Endpoint: endpoint.ConnectorSpec[mysql.Config]{Connector: endpoint.Connector[mysql.Config]{Image: variant.Connector.Image, Config: unverified}},
		}, state, "hunter2", "Invalid configuration", "Credentials in connection string", "Secret changed", "Secret removed")

		entry.AssertDiagnosticsHideSecrets(test, "acmeCo/shop", builder.CaptureSpec[mysql.Config, mysql.Resource]{
			Endpoint: endpoint.ConnectorSpec[mysql.Config]{Connector: endpoint.Connector[mysql.Config]{Image: variant.Connector.Image, Config: tunnelPassword}},
		}, state, "hunter2", "Password in connection string", "Secret changed")
	}
}

// variants are the resources of the connector, one per image.
var variants []resourcetest.Variant = []resourcetest.Variant{
	{Factory: New, Connector: self},
	{Factory: NewAurora, Connector: aurora},
	{Factory: NewRDS, Connector: rds},
}

// TestHostKeyRule checks the SSH host key rule on the tunnel of each sample, for every variant.
func TestHostKeyRule(test *testing.T) {
	var samples map[string]builder.CaptureSpec[mysql.Config, mysql.Resource] = resourcetest.CaptureSamples[builder.CaptureSpec[mysql.Config, mysql.Resource]](test, "../../catalog/capture/mysql/testdata")

	for _, variant := range variants {
		resourcetest.NewCapture[mysql.Config, mysql.Resource](test, variant.Factory, variant.Connector, fmt.Sprintf(secretsLive, variant.Connector.Image)).AssertHostKeyRule(test, samples)
	}
}
