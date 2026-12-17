package materializationclickhouse

import (
	"reflect"
	"slices"
	"testing"

	"github.com/estuary/terraform-provider-estuary/internal/catalog"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/common/endpoint"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/materialization"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/materialization/clickhouse"
	"github.com/estuary/terraform-provider-estuary/internal/resources/builder"
	"github.com/estuary/terraform-provider-estuary/internal/resources/resourcetest"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// clickHouseLive is a ClickHouse materialization as the dashboard publishes it: a sealed password, explicit endpoint
// defaults, the bindings of a source capture with their resource paths, and a runtime shard flag.
const clickHouseLive string = `
	endpoint:
		connector:
			image: ghcr.io/estuary/materialize-clickhouse:v1
			config:
				address: 123456789.us-east-1.aws.clickhouse.cloud:9440
				database: analytics
				hardDelete: false
				credentials:
					auth_type: user_password
					username: flow_materialize
					password_sops: ENC[AES256_GCM,data:abc,type:str]
				syncSchedule:
					syncFrequency: 30m
				advanced:
					sslmode: verify-full
					no_flow_document: false
				sops:
					gcp_kms:
						- resource_id: projects/example/locations/us-central1/keyRings/example/cryptoKeys/example
							created_at: "2026-01-01T00:00:00Z"
							enc: <encrypted>
					lastmodified: "2026-01-01T00:00:00Z"
					mac: ENC[AES256_GCM,data:jkl,type:str]
					encrypted_suffix: _sops
					version: 3.9.1
	source:
		capture: acmeCo/shop/source-postgres
	bindings:
		- resource:
				table: orders
				_meta:
					path: [orders]
			source: acmeCo/shop/orders
			fields:
				recommended: true
		- resource:
				table: events
				delta_updates: true
				partition_by: toYYYYMM(flow_published_at)
				_meta:
					path: [events]
			source: acmeCo/shop/events
			fields:
				recommended: true
			backfill: 2
	shards:
		flags:
			enable-runtime-v2: "true"
	expectPubId: "11:22:33:44:55:66:77:88"
`

func clickHouseSpec(config clickhouse.Config, bindings ...materialization.Binding[clickhouse.Resource]) builder.MaterializationSpec[clickhouse.Config, clickhouse.Resource] {
	return builder.MaterializationSpec[clickhouse.Config, clickhouse.Resource]{
		Endpoint: endpoint.ConnectorSpec[clickhouse.Config]{Connector: endpoint.Connector[clickhouse.Config]{Image: clickhouse.Image, Config: config}},
		Bindings: bindings,
	}
}

func TestClickHouseSamplesRoundTrip(test *testing.T) {
	resourcetest.AssertMaterializationSamplesRoundTrip[clickhouse.Config, clickhouse.Resource](test, connector, "../../catalog/materialization/clickhouse/testdata")
}

func TestClickHouseImportPlansNoChanges(test *testing.T) {
	var sourceCapture string = "acmeCo/shop/source-postgres"

	var config clickhouse.Config = clickhouse.Config{
		Address:      "123456789.us-east-1.aws.clickhouse.cloud:9440",
		Database:     "analytics",
		Credentials:  clickhouse.Credentials{AuthType: clickhouse.AuthTypeUserPassword, Username: "flow_materialize"},
		SyncSchedule: &materialization.SyncSchedule{SyncFrequency: "30m"},
		Advanced:     &clickhouse.Advanced{SSLMode: clickhouse.SSLModeVerifyFull},
	}

	entry := resourcetest.NewMaterialization[clickhouse.Config, clickhouse.Resource](test, New, connector, clickHouseLive)

	var state tftypes.Value = entry.ImportState(test, "acmeCo/warehouse/materialize-clickhouse", false)
	var undeclared builder.MaterializationSpec[clickhouse.Config, clickhouse.Resource] = clickHouseSpec(config)

	undeclared.Source = &materialization.Source{Capture: &sourceCapture}

	entry.AssertPlansNoChanges(test, "acmeCo/warehouse", undeclared, state)

	var declared builder.MaterializationSpec[clickhouse.Config, clickhouse.Resource] = clickHouseSpec(config,
		materialization.Binding[clickhouse.Resource]{
			Resource: clickhouse.Resource{Table: "orders"},
			Source:   materialization.BindingSource{Name: "acmeCo/shop/orders"},
		},
		materialization.Binding[clickhouse.Resource]{
			Resource: clickhouse.Resource{Table: "events", DeltaUpdates: true, PartitionBy: "toYYYYMM(flow_published_at)"},
			Source:   materialization.BindingSource{Name: "acmeCo/shop/events"},
		},
	)

	declared.Source = &materialization.Source{Capture: &sourceCapture}

	entry.AssertAppliesWithoutPublishing(test, "acmeCo/warehouse", declared, state)
}

func TestClickHouseTablesDifferingInCaseAreTwoBindings(test *testing.T) {
	var config clickhouse.Config = clickhouse.Config{
		Address:     "123456789.us-east-1.aws.clickhouse.cloud:9440",
		Database:    "analytics",
		Credentials: clickhouse.Credentials{AuthType: clickhouse.AuthTypeUserPassword, Username: "flow_materialize"},
	}

	var spec builder.MaterializationSpec[clickhouse.Config, clickhouse.Resource] = clickHouseSpec(config,
		materialization.Binding[clickhouse.Resource]{
			Resource: clickhouse.Resource{Table: "orders"},
			Source:   materialization.BindingSource{Name: "acmeCo/shop/orders"},
		},
		materialization.Binding[clickhouse.Resource]{
			Resource: clickhouse.Resource{Table: "Orders"},
			Source:   materialization.BindingSource{Name: "acmeCo/shop/orders"},
		},
	)

	entry := resourcetest.NewMaterialization[clickhouse.Config, clickhouse.Resource](test, New, connector, clickHouseLive)

	var state tftypes.Value = entry.ImportState(test, "acmeCo/warehouse/materialize-clickhouse", false)

	published, _ := entry.Apply(test, "acmeCo/warehouse", spec, state)

	var tables []string

	for _, binding := range catalog.Bindings(published) {
		tables = append(tables, catalog.BindingResource(binding)["table"].(string))
	}

	slices.Sort(tables)

	if want := []string{"Orders", "events", "orders"}; !slices.Equal(tables, want) {
		test.Errorf("published tables = %v, want %v", tables, want)
	}
}

func TestClickHouseDeclaredTableNeverTakesOverAnotherCase(test *testing.T) {
	var config clickhouse.Config = clickhouse.Config{
		Address:     "123456789.us-east-1.aws.clickhouse.cloud:9440",
		Database:    "analytics",
		Credentials: clickhouse.Credentials{AuthType: clickhouse.AuthTypeUserPassword, Username: "flow_materialize"},
	}

	var spec builder.MaterializationSpec[clickhouse.Config, clickhouse.Resource] = clickHouseSpec(config,
		materialization.Binding[clickhouse.Resource]{
			Resource: clickhouse.Resource{Table: "Orders"},
			Source:   materialization.BindingSource{Name: "acmeCo/shop/orders"},
		},
	)

	entry := resourcetest.NewMaterialization[clickhouse.Config, clickhouse.Resource](test, New, connector, clickHouseLive)

	var state tftypes.Value = entry.ImportState(test, "acmeCo/warehouse/materialize-clickhouse", false)

	published, _ := entry.Apply(test, "acmeCo/warehouse", spec, state)

	var paths [][]string

	for _, binding := range catalog.Bindings(published) {
		paths = append(paths, catalog.BindingResourcePath(binding))
	}

	if want := [][]string{{"orders"}, {"events"}, nil}; !reflect.DeepEqual(paths, want) {
		test.Errorf("published resource paths = %v, want the live orders and events kept and Orders added", paths)
	}
}

func TestClickHouseSecretsAreWriteOnly(test *testing.T) {
	var spec builder.MaterializationSpec[clickhouse.Config, clickhouse.Resource] = clickHouseSpec(clickhouse.Config{
		Address:     "123456789.us-east-1.aws.clickhouse.cloud:9440",
		Database:    "analytics",
		Credentials: clickhouse.Credentials{AuthType: clickhouse.AuthTypeUserPassword, Username: "flow_materialize", Password: "<password>"},
	})

	entry := resourcetest.NewMaterialization[clickhouse.Config, clickhouse.Resource](test, New, connector, "")

	entry.AssertWriteOnly(test, "warehouse", spec, resourcetest.ConfigPath("credentials", "password"))
}
