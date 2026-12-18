package bigquery

import (
	"encoding/json"
	"testing"

	"github.com/estuary/terraform-provider-estuary/internal/catalog/materialization"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/spectest"
)

func TestSpec(test *testing.T) {
	spectest.RunMaterializationSuite[Spec](test, spectest.Connector{Image: Image, Name: ConnectorName})
}

func TestSchemaConformance(test *testing.T) {
	spectest.AssertConformsToSchema[Config, Resource](test)
}

func TestEnumTagsMatchLists(test *testing.T) {
	spectest.AssertEnumTags[Spec](test, AuthTypes, materialization.DBTJobTriggerModes, materialization.OnIncompatibleSchemaChanges, materialization.TargetNamingStrategies)
}

func TestSampleFullSpec(test *testing.T) {
	spec := spectest.DecodeMaterializations[Spec](test, "testdata/full.yaml")["acmeCo/analytics/materialize-bigquery"]
	config := spec.Endpoint.Connector.Config

	if config.ProjectID != "acmeco-data" || config.BillingProjectID != "acmeco-billing" || config.Dataset != "analytics" || config.Region != "us-central1" {
		test.Error("unexpected project, billing project, dataset or region")
	}

	if config.Bucket != "acmeco-staging" || config.BucketPath != "estuary/analytics" || !config.HardDelete {
		test.Error("unexpected staging or hard delete settings")
	}

	if config.Credentials.AuthType != AuthTypeCredentialsJSON || !json.Valid([]byte(config.Credentials.CredentialsJSON)) {
		test.Error("expected a JSON key under credentials only")
	}

	if config.SyncSchedule == nil || config.SyncSchedule.SyncFrequency != "15m" || config.DBTJobTrigger == nil || config.DBTJobTrigger.Interval != "1h" {
		test.Error("expected a 15 minute sync schedule and an hourly dbt trigger")
	}

	if config.Advanced == nil || !config.Advanced.DisableFieldTruncation || !config.Advanced.NoFlowDocument {
		test.Error("expected field truncation and the root document requirement to be disabled")
	}

	spectest.AssertMaterializationResources(test, spec.Bindings, []Resource{
		{Table: "orders"},
		{Table: "orders", Dataset: "history", DeltaUpdates: true, PartitionBy: "DATE(created_at)"},
	})
}

func TestSampleGCPIAM(test *testing.T) {
	specs := spectest.DecodeMaterializations[Spec](test, "testdata/variants.yaml")
	iam := specs["acmeCo/bigquery/gcp-iam"].Endpoint.Connector.Config

	want := Credentials{
		AuthType:                        AuthTypeGCPIAM,
		GCPServiceAccountToImpersonate:  "loader@acmeco-data.iam.gserviceaccount.com",
		GCPWorkloadIdentityPoolAudience: "//iam.googleapis.com/projects/123456789012/locations/global/workloadIdentityPools/acmeco/providers/estuary",
	}

	if iam.Credentials != want {
		test.Error("expected IAM credentials without a service account key")
	}
}
