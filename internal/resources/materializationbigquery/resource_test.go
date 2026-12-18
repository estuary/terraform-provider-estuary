package materializationbigquery

import (
	"testing"

	"github.com/estuary/terraform-provider-estuary/internal/catalog"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/materialization"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/materialization/bigquery"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/spectest"
	"github.com/estuary/terraform-provider-estuary/internal/resources/resourcetest"
)

const samples string = "../../catalog/materialization/bigquery/testdata"

const bigQueryLive string = `
endpoint:
  connector:
    image: ghcr.io/estuary/materialize-bigquery:v3
    config:
      project_id: acmeco-data
      region: us-central1
      dataset: analytics
      bucket: acmeco-staging
      credentials:
        auth_type: CredentialsJSON
        credentials_json_sops: ENC[AES256_GCM,data:abc,type:str]
bindings:
  - source: acmeCo/shop/orders
    resource:
      table: orders
      _meta:
        path: [acmeco-data, analytics, orders]
    fields:
      recommended: true
  - source: acmeCo/shop/orders
    resource:
      dataset: history
      table: orders
      delta_updates: true
      partition_by: DATE(created_at)
      _meta:
        path: [acmeco-data, history, orders]
    fields:
      recommended: true
    backfill: 2
`

func TestBigQuerySamplesRoundTrip(test *testing.T) {
	resourcetest.AssertMaterializationSamplesRoundTrip[bigquery.Config, bigquery.Resource](test, connector, samples)
}

func TestBigQuerySecretsAreWriteOnly(test *testing.T) {
	entry := resourcetest.NewMaterialization[bigquery.Config, bigquery.Resource](test, New, connector, "")
	full := spectest.DecodeMaterializations[bigquery.Spec](test, samples+"/full.yaml")
	variants := spectest.DecodeMaterializations[bigquery.Spec](test, samples+"/variants.yaml")

	entry.AssertWriteOnly(test, "analytics", full["acmeCo/analytics/materialize-bigquery"],
		resourcetest.ConfigPath("credentials", "credentials_json"),
		resourcetest.ConfigPath("dbt_job_trigger", "api_key"))
	entry.AssertWriteOnly(test, "legacy", variants["acmeCo/bigquery/legacy"], resourcetest.ConfigPath("credentials_json"))
	entry.AssertWriteOnly(test, "iam", variants["acmeCo/bigquery/gcp-iam"])
}

func importedSpec() bigquery.Spec {
	var spec bigquery.Spec

	spec.Endpoint.Connector.Image = bigquery.Image
	spec.Endpoint.Connector.Config = bigquery.Config{
		ProjectID:   "acmeco-data",
		Region:      "us-central1",
		Dataset:     "analytics",
		Bucket:      "acmeco-staging",
		Credentials: &bigquery.Credentials{AuthType: bigquery.AuthTypeCredentialsJSON},
	}

	return spec
}

func TestBigQueryImportPreservesDatasets(test *testing.T) {
	entry := resourcetest.NewMaterialization[bigquery.Config, bigquery.Resource](test, New, connector, bigQueryLive)
	state := entry.ImportState(test, "acmeCo/analytics/materialize-bigquery", false)
	spec := importedSpec()

	entry.AssertPlansNoChanges(test, "acmeCo/analytics", spec, state)

	source := materialization.BindingSource{Name: "acmeCo/shop/orders"}
	spec.Bindings = []bigquery.Binding{
		{Source: source, Resource: bigquery.Resource{Table: "orders", Dataset: "history", DeltaUpdates: true, PartitionBy: "DATE(created_at)"}},
		{Source: source, Resource: bigquery.Resource{Table: "orders"}},
	}

	entry.AssertAppliesWithoutPublishing(test, "acmeCo/analytics", spec, state)
}

func TestBigQueryTableNamesAreCaseSensitive(test *testing.T) {
	entry := resourcetest.NewMaterialization[bigquery.Config, bigquery.Resource](test, New, connector, bigQueryLive)
	state := entry.ImportState(test, "acmeCo/analytics/materialize-bigquery", false)
	spec := importedSpec()
	spec.Bindings = []bigquery.Binding{{
		Source:   materialization.BindingSource{Name: "acmeCo/shop/orders"},
		Resource: bigquery.Resource{Table: "Orders", Dataset: "analytics"},
	}}

	published, _ := entry.Apply(test, "acmeCo/analytics", spec, state)
	bindings := catalog.Bindings(published)

	if len(bindings) != 3 || catalog.BindingResource(bindings[0])["table"] != "orders" || catalog.BindingResource(bindings[2])["table"] != "Orders" {
		test.Error("expected Orders to be added alongside both existing orders tables")
	}
}
