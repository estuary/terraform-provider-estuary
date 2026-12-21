package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func TestValidateResourceConfigRequiresSSHHostKeySettings(test *testing.T) {
	var ctx context.Context = context.Background()
	var knownHosts string = `"known_hosts": "ec2-123-4-567-89.compute-1.amazonaws.com ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIEIRMIiR7cvQDlXGmb8M79e91E+1/N1D4H4K3nTcdJG3", `
	var skip string = `"skip_host_key_verification": true, `

	server, err := providerserver.NewProtocol6WithError(New("test")())()

	if err != nil {
		test.Fatal(err)
	}

	typeNames := []string{
		"estuary_materialization_aurora_mysql",
		"estuary_materialization_aurora_postgres",
		"estuary_materialization_mysql",
		"estuary_materialization_postgres",
		"estuary_materialization_rds_mysql",
		"estuary_materialization_rds_postgres",
		"estuary_source_amazon_documentdb",
		"estuary_source_aurora_mysql",
		"estuary_source_aurora_postgres",
		"estuary_source_mongodb",
		"estuary_source_mysql",
		"estuary_source_mysql_batch",
		"estuary_source_postgres",
		"estuary_source_rds_mysql",
		"estuary_source_rds_postgres",
		"estuary_source_redshift_batch",
	}

	expectations := map[string]struct {
		hostKeySettings string
		errors          int
	}{
		"neither":     {hostKeySettings: ``, errors: 1},
		"known hosts": {hostKeySettings: knownHosts, errors: 0},
		"skipped":     {hostKeySettings: skip, errors: 0},
		"both":        {hostKeySettings: knownHosts + skip, errors: 1},
	}

	for _, typeName := range typeNames {
		for name, expectation := range expectations {
			var config []byte = []byte(`{"config": {"network_tunnel": {"ssh_forwarding": {` + expectation.hostKeySettings + `"ssh_endpoint": "ssh://ec2-user@ec2-123-4-567-89.compute-1.amazonaws.com:22", "private_key": "-----BEGIN OPENSSH PRIVATE KEY-----"}}}}`)

			validateResp, err := server.ValidateResourceConfig(ctx, &tfprotov6.ValidateResourceConfigRequest{
				TypeName:           typeName,
				Config:             &tfprotov6.DynamicValue{JSON: config},
				ClientCapabilities: &tfprotov6.ValidateResourceConfigClientCapabilities{WriteOnlyAttributesAllowed: true},
			})

			if err != nil {
				test.Fatalf("%s: %v", typeName, err)
			}

			var errors int
			var tunnelPath *tftypes.AttributePath = tftypes.NewAttributePath().WithAttributeName("config").WithAttributeName("network_tunnel").WithAttributeName("ssh_forwarding")

			for _, diagnostic := range validateResp.Diagnostics {
				if diagnostic.Severity == tfprotov6.DiagnosticSeverityError && diagnostic.Attribute.Equal(tunnelPath) {
					errors++
				}
			}

			if errors != expectation.errors {
				test.Errorf("%s, %s: diagnostics %v, want %d tunnel errors", typeName, name, validateResp.Diagnostics, expectation.errors)
			}
		}
	}
}
