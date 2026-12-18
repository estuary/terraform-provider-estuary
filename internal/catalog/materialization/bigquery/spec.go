package bigquery

import (
	"github.com/estuary/terraform-provider-estuary/internal/catalog/common/endpoint"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/materialization"
)

// Image is the BigQuery connector image.
const Image string = "ghcr.io/estuary/materialize-bigquery:v3"

// ConnectorName is the catalog name suffix for BigQuery materializations.
const ConnectorName string = "materialize-bigquery"

// AuthType selects how the connector authenticates with Google Cloud.
type AuthType string

const (
	AuthTypeCredentialsJSON AuthType = "CredentialsJSON"
	AuthTypeGCPIAM          AuthType = "GCPIAM"
)

// AuthTypes lists the supported authentication methods.
var AuthTypes = []AuthType{AuthTypeCredentialsJSON, AuthTypeGCPIAM}

// Credentials holds a service account key or a workload identity configuration.
type Credentials struct {
	AuthType                        AuthType `yaml:"auth_type" enum:"CredentialsJSON,GCPIAM" description:"Use 'CredentialsJSON' for a service account key or 'GCPIAM' for Workload Identity Federation."`
	CredentialsJSON                 string   `yaml:"credentials_json,omitempty" description:"Service account key as a JSON string for 'CredentialsJSON'. Write-only."`
	GCPServiceAccountToImpersonate  string   `yaml:"gcp_service_account_to_impersonate,omitempty" description:"Email of the service account to impersonate with 'GCPIAM'."`
	GCPWorkloadIdentityPoolAudience string   `yaml:"gcp_workload_identity_pool_audience,omitempty" description:"Audience for 'GCPIAM', in the form //iam.googleapis.com/projects/123456789012/locations/global/workloadIdentityPools/<pool>/providers/<provider>."`
}

// Advanced holds advanced BigQuery endpoint options.
type Advanced struct {
	DisableFieldTruncation bool   `yaml:"disableFieldTruncation,omitempty" description:"Disables field truncation. Very large values or deeply nested documents may then cause errors."`
	NoFlowDocument         bool   `yaml:"no_flow_document,omitempty" description:"Stops requiring the flow_document field in bindings with standard updates. Defaults to false."`
	FeatureFlags           string `yaml:"feature_flags,omitempty" description:"Experimental connector settings. Change these only as directed by Estuary support."`
}

// Config configures the BigQuery destination and its Cloud Storage staging bucket.
type Config struct {
	ProjectID        string                         `yaml:"project_id" description:"Google Cloud project ID that owns the BigQuery dataset."`
	Region           string                         `yaml:"region" description:"Location shared by the staging bucket and every dataset used by this materialization."`
	Dataset          string                         `yaml:"dataset" x-default-namespace:"true" description:"Default BigQuery dataset for tables whose bindings omit dataset."`
	Bucket           string                         `yaml:"bucket" description:"Cloud Storage bucket name for staging data, without the gs:// prefix."`
	BucketPath       string                         `yaml:"bucket_path,omitempty" description:"Object name prefix within the staging bucket."`
	BillingProjectID string                         `yaml:"billing_project_id,omitempty" description:"Google Cloud project billed for BigQuery jobs. Defaults to project_id."`
	HardDelete       bool                           `yaml:"hardDelete,omitempty" description:"Deletes rows when the source deletes them. By default, the _meta/op column marks deleted rows."`
	Credentials      *Credentials                   `yaml:"credentials,omitempty" description:"Google Cloud authentication. Required unless the materialization uses the legacy credentials_json field."`
	CredentialsJSON  string                         `yaml:"credentials_json,omitempty" description:"Legacy service account JSON for existing materializations. Ignored when credentials is set. Write-only."`
	SyncSchedule     *materialization.SyncSchedule  `yaml:"syncSchedule,omitempty" description:"When and how often transactions run."`
	DBTJobTrigger    *materialization.DBTJobTrigger `yaml:"dbt_job_trigger,omitempty" description:"Triggers a dbt Cloud job when new data is materialized."`
	Advanced         *Advanced                      `yaml:"advanced,omitempty" description:"Advanced connector options."`
}

// Resource identifies the BigQuery table for a binding.
type Resource struct {
	Table        string `yaml:"table" x-collection-name:"true" description:"BigQuery table name. The provider matches dataset and table names case-sensitively."`
	Dataset      string `yaml:"dataset,omitempty" x-schema-name:"true" description:"Dataset for this table, overriding config.dataset. Must be in config.region."`
	DeltaUpdates bool   `yaml:"delta_updates,omitempty" x-delta-updates:"true" description:"Appends changes instead of merging them into one row per key. Defaults to false. Switching from true to false requires setting or raising backfill.trigger on the binding or materialization in the same plan."`
	PartitionBy  string `yaml:"partition_by,omitempty" description:"BigQuery PARTITION BY expression, for example DATE(created_at). Changing it requires a backfill that drops and re-creates the table. Set or raise backfill.trigger on the binding or materialization in the same change."`
}

// Binding maps a source collection to its BigQuery table.
type Binding = materialization.Binding[Resource]

// EndpointSpec wraps the connector under endpoint.connector.
type EndpointSpec = endpoint.ConnectorSpec[Config]

// Spec is a BigQuery materialization entry.
type Spec = materialization.Spec[EndpointSpec, Resource]
