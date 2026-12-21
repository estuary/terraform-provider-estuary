package sourcepostgres

import (
	"context"
	"fmt"
	"reflect"
	"testing"

	"github.com/estuary/terraform-provider-estuary/internal/catalog"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/capture"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/capture/postgres"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/common/auth"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/common/endpoint"
	"github.com/estuary/terraform-provider-estuary/internal/resources/builder"
	"github.com/estuary/terraform-provider-estuary/internal/resources/resourcetest"
	"github.com/estuary/terraform-provider-estuary/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// rdsIAMLive is an Amazon RDS for PostgreSQL capture reached through a PrivateLink endpoint, authenticating with AWS
// IAM tokens generated for the RDS endpoint behind it.
const rdsIAMLive string = `
	endpoint:
		connector:
			image: ghcr.io/estuary/source-amazon-rds-postgres:v3
			config:
				address: vpce-123456789-123456789.vpce-svc-123456789.us-east-1.vpce.amazonaws.com:5432
				user: flow_capture
				database: postgres
				historyMode: false
				credentials:
					auth_type: AWSIAM
					aws_region: us-east-1
					aws_role_arn: arn:aws:iam::123456789012:role/estuary-rds-capture
					aws_rds_endpoint: my-instance.123456789.us-east-1.rds.amazonaws.com:5432
	bindings:
		- resource:
				_meta:
					path: [public, orders]
				namespace: public
				stream: orders
			target: acmeCo/shop/orders
	expectPubId: "11:22:33:44:55:66:77:88"
`

func TestPostgresSamplesRoundTrip(test *testing.T) {
	resourcetest.AssertCaptureSamplesRoundTrip[postgres.Config, postgres.Resource](test, self, "../../catalog/capture/postgres/testdata")
}

func TestRDSImportPlansNoChangesWithItsRDSEndpoint(test *testing.T) {
	var spec builder.CaptureSpec[postgres.Config, postgres.Resource] = builder.CaptureSpec[postgres.Config, postgres.Resource]{
		Endpoint: endpoint.ConnectorSpec[postgres.Config]{Connector: endpoint.Connector[postgres.Config]{
			Image: postgres.ImageAmazonRDS,
			Config: postgres.Config{
				Address:  "vpce-123456789-123456789.vpce-svc-123456789.us-east-1.vpce.amazonaws.com:5432",
				User:     "flow_capture",
				Database: "postgres",
				Credentials: &postgres.Credentials{
					DatabaseCredentials: auth.DatabaseCredentials{AuthType: auth.DatabaseAuthTypeAWSIAM, AWSRegion: "us-east-1", AWSRoleARN: "arn:aws:iam::123456789012:role/estuary-rds-capture"},
					AWSRDSEndpoint:      "my-instance.123456789.us-east-1.rds.amazonaws.com:5432",
				},
			},
		}},
	}

	entry := resourcetest.NewCapture[postgres.Config, postgres.Resource](test, NewRDS, rds, rdsIAMLive)

	var state tftypes.Value = entry.ImportState(test, "acmeCo/shop/source-amazon-rds-postgres", false)

	entry.AssertPlansNoChanges(test, "acmeCo/shop", spec, state)

	spec.Bindings = []capture.Binding[postgres.Resource]{{Resource: postgres.Resource{Namespace: "public", Stream: "orders"}, Target: "acmeCo/shop/orders"}}

	entry.AssertAppliesWithoutPublishing(test, "acmeCo/shop", spec, state)
}

func TestRDSApplyPublishesAChangedRDSEndpoint(test *testing.T) {
	var spec builder.CaptureSpec[postgres.Config, postgres.Resource] = builder.CaptureSpec[postgres.Config, postgres.Resource]{
		Endpoint: endpoint.ConnectorSpec[postgres.Config]{Connector: endpoint.Connector[postgres.Config]{
			Image: postgres.ImageAmazonRDS,
			Config: postgres.Config{
				Address:  "vpce-123456789-123456789.vpce-svc-123456789.us-east-1.vpce.amazonaws.com:5432",
				User:     "flow_capture",
				Database: "postgres",
				Credentials: &postgres.Credentials{
					DatabaseCredentials: auth.DatabaseCredentials{AuthType: auth.DatabaseAuthTypeAWSIAM, AWSRegion: "us-east-1", AWSRoleARN: "arn:aws:iam::123456789012:role/estuary-rds-capture"},
					AWSRDSEndpoint:      "my-replica.123456789.us-east-1.rds.amazonaws.com",
				},
			},
		}},
		Bindings: []capture.Binding[postgres.Resource]{{Resource: postgres.Resource{Namespace: "public", Stream: "orders"}, Target: "acmeCo/shop/orders"}},
	}

	entry := resourcetest.NewCapture[postgres.Config, postgres.Resource](test, NewRDS, rds, rdsIAMLive)

	var state tftypes.Value = entry.ImportState(test, "acmeCo/shop/source-amazon-rds-postgres", false)

	published, _ := entry.Apply(test, "acmeCo/shop", spec, state)

	var want map[string]any = map[string]any{
		"auth_type":        "AWSIAM",
		"aws_region":       "us-east-1",
		"aws_role_arn":     "arn:aws:iam::123456789012:role/estuary-rds-capture",
		"aws_rds_endpoint": "my-replica.123456789.us-east-1.rds.amazonaws.com",
	}

	if credentials := utils.Lookup(published, catalog.EndpointKey, catalog.ConnectorKey, catalog.ConfigKey, "credentials"); !reflect.DeepEqual(credentials, want) {
		test.Errorf("published credentials = %v, want the configured RDS endpoint, %v", credentials, want)
	}
}

func TestRDSEndpointRejectsCredentials(test *testing.T) {
	var ctx context.Context = context.Background()
	var schemaResp resource.SchemaResponse

	NewRDS().Schema(ctx, resource.SchemaRequest{}, &schemaResp)

	config, _ := schemaResp.Schema.Attributes["config"].(schema.SingleNestedAttribute)
	credentials, _ := config.Attributes["credentials"].(schema.SingleNestedAttribute)
	rdsEndpoint, _ := credentials.Attributes["aws_rds_endpoint"].(schema.StringAttribute)

	expectations := map[string]struct {
		value string
		valid bool
	}{
		"host":            {value: "my-instance.123456789.us-east-1.rds.amazonaws.com", valid: true},
		"host and port":   {value: "my-instance.123456789.us-east-1.rds.amazonaws.com:5432", valid: true},
		"user info":       {value: "flow_capture:secret@my-instance.123456789.us-east-1.rds.amazonaws.com:5432", valid: false},
		"password option": {value: "my-instance.123456789.us-east-1.rds.amazonaws.com:5432?password=secret", valid: false},
	}

	if len(rdsEndpoint.Validators) == 0 {
		test.Fatal("aws_rds_endpoint has no validators, want the credentials check")
	}

	for name, expected := range expectations {
		var validateResp validator.StringResponse

		for _, check := range rdsEndpoint.Validators {
			check.ValidateString(ctx, validator.StringRequest{Path: path.Root("aws_rds_endpoint"), ConfigValue: types.StringValue(expected.value)}, &validateResp)
		}

		if validateResp.Diagnostics.HasError() == expected.valid {
			test.Errorf("%s: diagnostics = %v, want valid = %v", name, validateResp.Diagnostics, expected.valid)
		}
	}
}

// secretsLive is a capture through an SSH tunnel, without bindings, whose image each variant fills in.
const secretsLive string = `
	endpoint:
		connector:
			image: %s
			config:
				address: db.example.com:5432
				user: flow_capture
				database: postgres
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
	var unverified postgres.Config = postgres.Config{
		Address:  "flow_capture:hunter2@db.example.com:5432",
		User:     "flow_capture",
		Database: "postgres",
		Credentials: &postgres.Credentials{
			DatabaseCredentials: auth.DatabaseCredentials{AuthType: auth.DatabaseAuthTypeAWSIAM, AWSRegion: "us-east-1", AWSRoleARN: "arn:aws:iam::123456789012:role/estuary-rds-capture"},
			AWSRDSEndpoint:      "flow_capture:hunter2@my-instance.123456789.us-east-1.rds.amazonaws.com:5432",
		},
		NetworkTunnel: &endpoint.NetworkTunnel{SSHForwarding: &endpoint.SSHForwarding{
			SSHEndpoint: "ssh://ec2-user@bastion.example.com:22",
			PrivateKey:  "-----BEGIN OPENSSH PRIVATE KEY-----\nhunter2\n-----END OPENSSH PRIVATE KEY-----",
		}},
	}

	var tunnelPassword postgres.Config = postgres.Config{
		Address:  "db.example.com:5432",
		User:     "flow_capture",
		Password: "hunter2",
		Database: "postgres",
		NetworkTunnel: &endpoint.NetworkTunnel{SSHForwarding: &endpoint.SSHForwarding{
			SSHEndpoint:             "ssh://ec2-user:hunter2@bastion.example.com:22",
			PrivateKey:              "-----BEGIN OPENSSH PRIVATE KEY-----\nhunter2\n-----END OPENSSH PRIVATE KEY-----",
			SkipHostKeyVerification: true,
		}},
	}

	for _, variant := range variants {
		entry := resourcetest.NewCapture[postgres.Config, postgres.Resource](test, variant.Factory, variant.Connector, fmt.Sprintf(secretsLive, variant.Connector.Image))

		var state tftypes.Value = entry.ImportState(test, "acmeCo/shop/"+variant.Connector.ConnectorName, false)

		entry.AssertDiagnosticsHideSecrets(test, "acmeCo/shop", builder.CaptureSpec[postgres.Config, postgres.Resource]{
			Endpoint: endpoint.ConnectorSpec[postgres.Config]{Connector: endpoint.Connector[postgres.Config]{Image: variant.Connector.Image, Config: unverified}},
		}, state, "hunter2", "Invalid configuration", "Credentials in connection string", "Secret changed", "Secret removed")

		entry.AssertDiagnosticsHideSecrets(test, "acmeCo/shop", builder.CaptureSpec[postgres.Config, postgres.Resource]{
			Endpoint: endpoint.ConnectorSpec[postgres.Config]{Connector: endpoint.Connector[postgres.Config]{Image: variant.Connector.Image, Config: tunnelPassword}},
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
	var samples map[string]builder.CaptureSpec[postgres.Config, postgres.Resource] = resourcetest.CaptureSamples[builder.CaptureSpec[postgres.Config, postgres.Resource]](test, "../../catalog/capture/postgres/testdata")

	for _, variant := range variants {
		resourcetest.NewCapture[postgres.Config, postgres.Resource](test, variant.Factory, variant.Connector, fmt.Sprintf(secretsLive, variant.Connector.Image)).AssertHostKeyRule(test, samples)
	}
}
