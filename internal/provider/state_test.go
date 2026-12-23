package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func TestUpgradeResourceStateReadsListBindings(test *testing.T) {
	var ctx context.Context = context.Background()
	var typeName string = "estuary_source_postgres"
	var stateValue tftypes.Value
	var attributes map[string]tftypes.Value
	var bindings []tftypes.Value
	var rawState []byte = []byte(`{
		"name": "acmeCo/postgres/source-postgres",
		"catalog_name": "acmeCo/postgres/source-postgres",
		"keep_unmanaged_bindings": true,
		"bindings": [
			{
				"name": "acmeCo/postgres/users",
				"target": "acmeCo/postgres/users",
				"resource": {"namespace": "public", "stream": "users", "primary_key": ["id"]},
				"resource_path": ["public", "users"]
			},
			{
				"name": "acmeCo/postgres/orders",
				"target": "acmeCo/postgres/orders",
				"resource": {"namespace": "public", "stream": "orders"},
				"resource_path": ["public", "orders"]
			}
		]
	}`)

	server, err := providerserver.NewProtocol6WithError(New("test")())()

	if err != nil {
		test.Fatal(err)
	}

	schemaResp, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})

	if err != nil || schemaResp.ResourceSchemas[typeName] == nil {
		test.Fatalf("GetProviderSchema = %v (%v), want the %s schema", schemaResp, err, typeName)
	}

	var stateType tftypes.Type = schemaResp.ResourceSchemas[typeName].ValueType()

	upgradeResp, err := server.UpgradeResourceState(ctx, &tfprotov6.UpgradeResourceStateRequest{
		TypeName: typeName,
		Version:  schemaResp.ResourceSchemas[typeName].Version,
		RawState: &tfprotov6.RawState{JSON: rawState},
	})

	if err != nil || len(upgradeResp.Diagnostics) > 0 || upgradeResp.UpgradedState == nil {
		test.Fatalf("UpgradeResourceState = %v (%v), want the state without diagnostics", upgradeResp, err)
	}

	stateValue, err = upgradeResp.UpgradedState.Unmarshal(stateType)

	if err == nil {
		err = stateValue.As(&attributes)
	}

	if err == nil {
		err = attributes["bindings"].As(&bindings)
	}

	if err != nil {
		test.Fatal(err)
	}

	if _, isSet := attributes["bindings"].Type().(tftypes.Set); !isSet || len(bindings) != 2 {
		test.Fatalf("bindings = %v, want a set of both stored bindings", attributes["bindings"])
	}

	for _, want := range []string{"users", "orders"} {
		var found bool

		for _, binding := range bindings {
			var bindingAttributes, resourceAttributes map[string]tftypes.Value
			var stream string

			if binding.As(&bindingAttributes) != nil || bindingAttributes["resource"].As(&resourceAttributes) != nil || resourceAttributes["stream"].As(&stream) != nil {
				continue
			}

			found = found || (stream == want && bindingAttributes["target"].Equal(tftypes.NewValue(tftypes.String, "acmeCo/postgres/"+want)))
		}

		if !found {
			test.Errorf("bindings = %v, want the stored %s binding with its target", bindings, want)
		}
	}
}

// State written before the SSH tunnel had its host key attributes decodes, with both attributes null.
func TestUpgradeResourceStateReadsTunnelsWithoutHostKeys(test *testing.T) {
	var ctx context.Context = context.Background()
	var stateValue tftypes.Value
	var rawState []byte = []byte(`{
		"name": "acmeCo/shop",
		"catalog_name": "acmeCo/shop/source-postgres",
		"config": {
			"address": "db.example.com:5432",
			"user": "flow_capture",
			"database": "postgres",
			"history_mode": false,
			"network_tunnel": {
				"ssh_forwarding": {
					"ssh_endpoint": "ssh://ec2-user@bastion.example.com:22",
					"private_key_hash": "<hash>"
				}
			}
		}
	}`)

	server, err := providerserver.NewProtocol6WithError(New("test")())()

	if err != nil {
		test.Fatal(err)
	}

	schemaResp, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})

	if err != nil {
		test.Fatal(err)
	}

	for _, typeName := range []string{"estuary_source_postgres", "estuary_source_mysql", "estuary_source_mongodb", "estuary_materialization_postgres", "estuary_materialization_mysql"} {
		test.Run(typeName, func(test *testing.T) {
			if schemaResp.ResourceSchemas[typeName] == nil {
				test.Fatalf("the provider has no %s schema", typeName)
			}

			upgradeResp, err := server.UpgradeResourceState(ctx, &tfprotov6.UpgradeResourceStateRequest{
				TypeName: typeName,
				Version:  schemaResp.ResourceSchemas[typeName].Version,
				RawState: &tfprotov6.RawState{JSON: rawState},
			})

			if err != nil || len(upgradeResp.Diagnostics) > 0 || upgradeResp.UpgradedState == nil {
				test.Fatalf("UpgradeResourceState = %v (%v), want the state without diagnostics", upgradeResp, err)
			}

			stateValue, err = upgradeResp.UpgradedState.Unmarshal(schemaResp.ResourceSchemas[typeName].ValueType())

			if err != nil {
				test.Fatal(err)
			}

			var forwarding *tftypes.AttributePath = tftypes.NewAttributePath().WithAttributeName("config").WithAttributeName("network_tunnel").WithAttributeName("ssh_forwarding")

			for attribute, wantNull := range map[string]bool{"ssh_endpoint": false, "known_hosts": true, "skip_host_key_verification": true} {
				value, _, err := tftypes.WalkAttributePath(stateValue, forwarding.WithAttributeName(attribute))

				if stored, isValue := value.(tftypes.Value); err != nil || !isValue || stored.IsNull() != wantNull {
					test.Errorf("%s = %v (%v), want null = %v", attribute, value, err, wantNull)
				}
			}
		})
	}
}

// TestUpgradeResourceStateReadsPostgresCredentialsWithoutRDSEndpoint checks that state written before the PostgreSQL
// capture credentials had aws_rds_endpoint decodes, with the attribute null.
func TestUpgradeResourceStateReadsPostgresCredentialsWithoutRDSEndpoint(test *testing.T) {
	var ctx context.Context = context.Background()
	var stateValue tftypes.Value
	var rawState []byte = []byte(`{
		"name": "acmeCo/shop",
		"catalog_name": "acmeCo/shop/source-amazon-rds-postgres",
		"config": {
			"address": "my-instance.123456789.us-east-1.rds.amazonaws.com:5432",
			"user": "flow_capture",
			"database": "postgres",
			"history_mode": false,
			"credentials": {
				"auth_type": "AWSIAM",
				"aws_region": "us-east-1",
				"aws_role_arn": "arn:aws:iam::123456789012:role/estuary-rds-capture"
			}
		}
	}`)

	server, err := providerserver.NewProtocol6WithError(New("test")())()

	if err != nil {
		test.Fatal(err)
	}

	schemaResp, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})

	if err != nil {
		test.Fatal(err)
	}

	for _, typeName := range []string{"estuary_source_postgres", "estuary_source_aurora_postgres", "estuary_source_rds_postgres"} {
		test.Run(typeName, func(test *testing.T) {
			if schemaResp.ResourceSchemas[typeName] == nil {
				test.Fatalf("the provider has no %s schema", typeName)
			}

			upgradeResp, err := server.UpgradeResourceState(ctx, &tfprotov6.UpgradeResourceStateRequest{
				TypeName: typeName,
				Version:  schemaResp.ResourceSchemas[typeName].Version,
				RawState: &tfprotov6.RawState{JSON: rawState},
			})

			if err != nil || len(upgradeResp.Diagnostics) > 0 || upgradeResp.UpgradedState == nil {
				test.Fatalf("UpgradeResourceState = %v (%v), want the state without diagnostics", upgradeResp, err)
			}

			stateValue, err = upgradeResp.UpgradedState.Unmarshal(schemaResp.ResourceSchemas[typeName].ValueType())

			if err != nil {
				test.Fatal(err)
			}

			var credentials *tftypes.AttributePath = tftypes.NewAttributePath().WithAttributeName("config").WithAttributeName("credentials")

			for attribute, wantNull := range map[string]bool{"auth_type": false, "aws_role_arn": false, "aws_rds_endpoint": true} {
				value, _, err := tftypes.WalkAttributePath(stateValue, credentials.WithAttributeName(attribute))

				if stored, isValue := value.(tftypes.Value); err != nil || !isValue || stored.IsNull() != wantNull {
					test.Errorf("%s = %v (%v), want null = %v", attribute, value, err, wantNull)
				}
			}
		})
	}
}
