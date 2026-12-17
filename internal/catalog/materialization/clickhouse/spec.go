package clickhouse

import (
	"github.com/estuary/terraform-provider-estuary/internal/catalog/common/endpoint"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/materialization"
)

// AuthType is how the connector authenticates with ClickHouse.
type AuthType string

// SSLMode controls whether the connection uses TLS and how strictly the server certificate is verified.
type SSLMode string

// Image is the ClickHouse connector image.
const Image string = "ghcr.io/estuary/materialize-clickhouse:v1"

// ConnectorName is the catalog name suffix of the connector's tasks, as the dashboard names them.
const ConnectorName string = "materialize-clickhouse"

const AuthTypeUserPassword AuthType = "user_password"

// AuthTypes lists every supported auth type, useful for schema validators.
var AuthTypes = []AuthType{
	AuthTypeUserPassword,
}

const (
	SSLModeDisable    SSLMode = "disable"
	SSLModeRequire    SSLMode = "require"
	SSLModeVerifyFull SSLMode = "verify-full"
)

// SSLModes lists every supported SSL mode, useful for schema validators.
var SSLModes = []SSLMode{
	SSLModeDisable,
	SSLModeRequire,
	SSLModeVerifyFull,
}

// Credentials is the ClickHouse user the connector authenticates as.
type Credentials struct {
	AuthType AuthType `yaml:"auth_type" enum:"user_password" description:"Authentication method. Only 'user_password' is supported."`
	Username string   `yaml:"username" description:"ClickHouse user to connect as."`
	Password string   `yaml:"password,omitempty" description:"Password of the user. The connector requires it; an imported materialization can leave it out to keep the password Estuary holds. Write-only."`
}

// Advanced holds the advanced endpoint options.
type Advanced struct {
	SSLMode        SSLMode `yaml:"sslmode,omitempty" enum:"disable,require,verify-full" description:"TLS of the connection: 'disable', 'require' or 'verify-full'. Defaults to 'verify-full'."`
	FeatureFlags   string  `yaml:"feature_flags,omitempty" description:"Connector settings for edge cases and experimental features, see https://docs.estuary.dev/guides/advanced-usage/feature-flags/. Intended for Estuary internal use: change them only as directed by Estuary support."`
	NoFlowDocument bool    `yaml:"no_flow_document,omitempty" description:"Stops requiring the root document for standard updates. Defaults to false."`
}

// Config is the materialize-clickhouse connector configuration.
type Config struct {
	Address      string                        `yaml:"address" credentials:"forbidden" description:"Host of the ClickHouse server, as host[:port] (e.g., '123456789.us-east-1.aws.clickhouse.cloud:9440'). The port defaults to 9440, or 9000 when advanced.sslmode is 'disable'. The plan rejects credentials in it, such as user:password@ or a password, token, API key or signature option, as state and logs would hold them in plain text. Credentials found in the live value show as ***."`
	Database     string                        `yaml:"database" description:"ClickHouse database to materialize into."`
	HardDelete   bool                          `yaml:"hardDelete,omitempty" description:"Deletes rows from the destination when they're deleted in the source. Otherwise _meta/op marks deleted rows (soft delete). Defaults to false. Standard-updates tables then need an _is_deleted column and a ReplacingMergeTree engine using it, which the connector sets only when it creates a table. Enabling it on existing tables requires a backfill, which re-creates them: in the same change, set or raise backfill.trigger of each standard-updates binding, or the materialization's, or the connector fails to start."`
	Credentials  Credentials                   `yaml:"credentials" description:"How the connector authenticates with ClickHouse."`
	SyncSchedule *materialization.SyncSchedule `yaml:"syncSchedule,omitempty" description:"Schedule of the materialization transactions."`
	Advanced     *Advanced                     `yaml:"advanced,omitempty" description:"Options for advanced users, rarely needed."`
}

// Resource identifies the target ClickHouse table.
type Resource struct {
	Table        string `yaml:"table" x-collection-name:"true" description:"ClickHouse table to materialize into. Case-sensitive, so Orders and orders are two tables."`
	DeltaUpdates bool   `yaml:"delta_updates,omitempty" x-delta-updates:"true" description:"Whether the binding uses delta updates. Defaults to false. Switching it from true to false requires a backfill: in the same change, set or raise backfill.trigger, or set or raise the materialization's, which backfills every enabled binding, or the plan fails."`
	PartitionBy  string `yaml:"partition_by,omitempty" description:"Expression of the table's PARTITION BY clause (e.g., 'toYYYYMM(flow_published_at)'). Changing it on an existing binding requires a backfill, which drops and re-creates the table: in the same change, set or raise backfill.trigger, or set or raise the materialization's, or the apply fails."`
}

// Binding maps a source collection to its ClickHouse table.
type Binding = materialization.Binding[Resource]

// EndpointSpec wraps the connector under endpoint.connector.
type EndpointSpec = endpoint.ConnectorSpec[Config]

// Spec is a ClickHouse materialization entry.
type Spec = materialization.Spec[EndpointSpec, Resource]
