# PostgreSQL Captures

[Back to the provider documentation](../../../README.md)

These resources manage PostgreSQL capture connectors. Each binding captures one table into an Estuary collection, using change data capture through PostgreSQL logical replication: an initial backfill of the table contents, followed by its inserts, updates and deletes as they happen.

They're configured the same way. Pick the resource matching your database:

| Resource | Database | Default image | Connector name |
|---|---|---|---|
| `estuary_source_postgres` | [PostgreSQL](https://docs.estuary.dev/reference/Connectors/capture-connectors/PostgreSQL/), self-hosted or on Google Cloud SQL, Azure Database for PostgreSQL and other platforms | `ghcr.io/estuary/source-postgres:v3` | `source-postgres` |
| `estuary_source_aurora_postgres` | [Amazon Aurora for PostgreSQL](https://docs.estuary.dev/reference/Connectors/capture-connectors/PostgreSQL/amazon-aurora-postgres/) | `ghcr.io/estuary/source-amazon-aurora-postgres:v3` | `source-amazon-aurora-postgres` |
| `estuary_source_rds_postgres` | [Amazon RDS for PostgreSQL](https://docs.estuary.dev/reference/Connectors/capture-connectors/PostgreSQL/amazon-rds-postgres/) | `ghcr.io/estuary/source-amazon-rds-postgres:v3` | `source-amazon-rds-postgres` |

## Table of Contents

- [Example Usage](#example-usage)
- [Attributes](#attributes)
  - [`auto_discover`](#auto_discover)
  - [`backfill`](#backfill)
  - [`config`](#config)
  - [`config.credentials`](#configcredentials)
  - [`config.discovery_filters`](#configdiscovery_filters)
  - [`config.network_tunnel`](#confignetwork_tunnel)
  - [`config.advanced`](#configadvanced)
  - [`bindings`](#bindings)
  - [`bindings.backfill`](#bindingsbackfill)
  - [`bindings.resource`](#bindingsresource)
- [Data Source](#data-source)

## Example Usage

An Amazon Aurora capture of two tables with password authentication, with auto discovery adding every new table of the `public` schema:

```hcl
variable "postgres_password" {
  type      = string
  sensitive = true
}

resource "estuary_source_aurora_postgres" "shop" {
  name = "aurora"

  auto_discover = {
    add_new_bindings                = true
    evolve_incompatible_collections = true
  }

  config = {
    address      = "shop.cluster-123456789.us-east-1.rds.amazonaws.com:5432"
    user         = "flow_capture"
    database     = "shop"
    history_mode = false

    credentials = {
      auth_type = "UserPassword"
      password  = var.postgres_password
    }

    discovery_filters = {
      include_schemas = ["public"]
    }
  }

  bindings = [
    {
      resource = {
        namespace = "public"
        stream    = "users"
      }
    },
    {
      resource = {
        namespace = "public"
        stream    = "orders"
      }
      target = "acmeCo/shop/orders"
    },
  ]
}
```

With `tenant = "acmeCo/"` set on the provider, this creates the capture `acmeCo/aurora/source-amazon-aurora-postgres`. The `users` binding sets no `target`, so its data lands in the collection the connector discovery names, such as `acmeCo/aurora/public/users`.

An Amazon RDS capture with AWS IAM authentication, capturing every change event without reducing them, with a high priority table and a table captured without a backfill:

```hcl
resource "estuary_source_rds_postgres" "events" {
  name = "rds/events"

  config = {
    address      = "events.123456789.us-east-1.rds.amazonaws.com:5432"
    user         = "flow_capture"
    database     = "events"
    history_mode = true

    credentials = {
      auth_type    = "AWSIAM"
      aws_region   = "us-east-1"
      aws_role_arn = "arn:aws:iam::123456789012:role/estuary-rds-capture"
    }
  }

  bindings = [
    {
      resource = {
        namespace = "public"
        stream    = "accounts"
        priority  = 10
      }
    },
    {
      resource = {
        namespace = "public"
        stream    = "audit_log"
      }
      backfill = {
        mode = "Only Changes"
      }
    },
  ]
}
```

Connecting through an SSH bastion host, with a dedicated publication and replication slot:

```hcl
variable "ssh_private_key" {
  type      = string
  sensitive = true
}

resource "estuary_source_aurora_postgres" "private" {
  name = "aurora/private"

  config = {
    address      = "private.cluster-123456789.us-east-1.rds.amazonaws.com:5432"
    user         = "flow_capture"
    database     = "shop"
    history_mode = false

    credentials = {
      auth_type = "UserPassword"
      password  = var.postgres_password
    }

    network_tunnel = {
      ssh_forwarding = {
        ssh_endpoint = "ssh://ec2-user@ec2-123-4-567-89.compute-1.amazonaws.com:22"
        private_key  = var.ssh_private_key
        known_hosts  = "ec2-123-4-567-89.compute-1.amazonaws.com ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAICgvE6rQYkfQGXKCdDuM5E0v1DG4uDzGqizWTZBE/9QX"
      }
    }

    advanced = {
      publication_name = "estuary_publication"
      slot_name        = "estuary_slot"
      sslmode          = "require"
      source_tag       = "aurora-private"
    }
  }

  bindings = [
    {
      resource = {
        namespace = "public"
        stream    = "payments"
      }
    },
  ]
}
```

> [!NOTE]
> `password` and `private_key` are [write-only](https://developer.hashicorp.com/terraform/language/resources/ephemeral#write-only-arguments) attributes: Terraform never stores them in state or shows them in plans, and keeps only a salted hash of each to detect changes. See [Secrets](../../../docs/guides/secrets.md).

## Attributes

| Attribute | Type | Required | Description |
|---|---|---|---|
| `name` | String | Yes | Capture name (e.g., `aurora`). The provider `tenant` is added in front and the connector name of the resource (e.g., `/source-amazon-aurora-postgres`) at the end, unless they're already there. |
| `catalog_name` | String | Read-only | Catalog name the capture was created or imported under, with the tenant and connector name. Refreshes and deletions address it, so a provider `tenant` change replaces the capture. |
| `data_plane` | String | No | Data plane the capture runs in (e.g., `ops/dp/public/example-data-plane`), defaulting to the provider `data_plane` when the capture is created. Estuary can't move a live capture, so setting another data plane than it runs in fails the plan. See [Use Several Data Planes](../../../docs/guides/multiple-environments.md#use-several-data-planes). |
| `image` | String | No | Connector image. Defaults to the default image of the resource, see the table above, and only its tag can change. See [Connector Versions](../../../docs/guides/task-settings.md#connector-versions). |
| `auto_discover` | Object | No | Periodically checks the database for new tables and schema changes. See [`auto_discover`](#auto_discover). |
| `config` | Object | Yes | Connection, authentication and replication settings of the database. See [`config`](#config). |
| `bindings` | Set of Objects | Yes | Captured tables, one per binding. Their order doesn't matter, as Estuary identifies a binding by its resource path, so plans show only the bindings added, removed or changed. See [`bindings`](#bindings). |
| `shards` | Dynamic | No | Shard settings of the capture, with Estuary's own keys, e.g. `{ logLevel = "debug", disable = true }`. See [Shard Settings](../../../docs/guides/task-settings.md#shard-settings). |
| `keep_unmanaged_bindings` | Bool | No | Leaves the live bindings your configuration doesn't declare, such as those Estuary or the dashboard adds, untouched. `false` manages every binding, removing undeclared ones. Can't be `false` with `auto_discover`. Defaults to `true`. A provider control Estuary never sees. See [Bindings](../../../docs/guides/bindings.md). |
| `backfill` | Object | No | Backfill control of the whole capture. See [`backfill`](#backfill). |

### `auto_discover`

| Attribute | Type | Required | Description |
|---|---|---|---|
| `add_new_bindings` | Bool | No | Adds a binding for each table found in the database that isn't declared, when the capture is created and on each later discovery. Terraform doesn't manage those bindings; declare a binding to manage it. |
| `evolve_incompatible_collections` | Bool | No | Automatically updates the target collections when the source schema changes in a way they can't accept. |

### `backfill`

Backfill control of the whole capture, as the dashboard's **Backfill** button and **Backfill mode**. See [Backfill Control](../../../docs/guides/backfills.md#backfill-control).

| Attribute | Type | Required | Description |
|-----------|------|----------|-------------|
| `trigger` | Number | No | Set or raise it to backfill every enabled binding of the capture, including those Terraform doesn't manage. Disabled bindings are skipped. Setting it when the capture is created, or in the first apply after its import, backfills nothing. At least 1, and can't be lowered. See [Backfill Control](../../../docs/guides/backfills.md#backfill-control). |
| `strategy` | String | No | Default strategy of the bindings, which a binding's `backfill.strategy` overrides: `incremental` (default) captures again into the existing collection, `dataflowReset` resets the collection instead, backfilling its materializations and truncating their tables. Changing it alone publishes nothing. |

### `config`

| Attribute | Type | Required | Description |
|---|---|---|---|
| `address` | String | Yes | Host or `host:port` of the database, as shown in the RDS console (e.g., `shop.cluster-123456789.us-east-1.rds.amazonaws.com:5432`). The port defaults to `5432`. The plan rejects credentials in it, such as `user:password@` or a password, token, API key or signature option, as state and logs would hold them in plain text. Credentials found in the live value show as `***`. |
| `user` | String | Yes | Database user to authenticate as, usually `flow_capture`. |
| `database` | String | Yes | Logical database to capture from, usually `postgres`. |
| `credentials` | Object | No | How the user authenticates. See [`config.credentials`](#configcredentials). Set it, or the deprecated `password`, for the capture to connect. |
| `password` | String | No | Deprecated form of `credentials` with `auth_type = "UserPassword"`, still accepted for existing captures. Write-only, see the note above. |
| `password_hash` | String | Read-only | Salted hash of `password`, used to detect when it changes. |
| `history_mode` | Bool | Yes | Captures every change event as its own document instead of reducing them to the latest state of each row. |
| `discovery_filters` | Object | No | Restricts which tables discovery finds. See [`config.discovery_filters`](#configdiscovery_filters). |
| `network_tunnel` | Object | No | Connects through an SSH server acting as a bastion host. See [`config.network_tunnel`](#confignetwork_tunnel). |
| `advanced` | Object | No | Options for advanced users, rarely needed. See [`config.advanced`](#configadvanced). |

### `config.credentials`

| Attribute | Type | Required | Description |
|---|---|---|---|
| `auth_type` | String | Yes | Authentication method: `UserPassword`, `AWSIAM`, `GCPIAM` or `AzureIAM`. Only the attributes of the selected method are used. |
| `password` | String | With `UserPassword` | Password of the database user. Write-only, see the note above. |
| `password_hash` | String | Read-only | Salted hash of `password`, used to detect when it changes. |
| `aws_region` | String | With `AWSIAM` | AWS region of the cluster or instance (e.g., `us-east-1`). |
| `aws_role_arn` | String | With `AWSIAM` | ARN of the IAM role Estuary assumes to connect, see the [AWS IAM guide](https://docs.estuary.dev/guides/iam-auth/aws/). |
| `aws_rds_endpoint` | String | No | Host or `host:port` of the RDS or Aurora endpoint the connector generates its authentication tokens for, with `AWSIAM`. Only needed when `address` points at something in front of the database, such as a PrivateLink endpoint or a load balancer. Defaults to `address`. The port defaults to 5432. The plan rejects credentials in it, such as `user:password@` or a password, token, API key or signature option, as state and logs would hold them in plain text. Credentials found in the live value show as `***`. |
| `gcp_service_account_to_impersonate` | String | With `GCPIAM` | Email of the Google Cloud service account used for IAM authentication. |
| `gcp_workload_identity_pool_audience` | String | With `GCPIAM` | Audience of the workload identity pool, in the form `//iam.googleapis.com/projects/123456789012/locations/global/workloadIdentityPools/<pool>/providers/<provider>`. |
| `azure_client_id` | String | With `AzureIAM` | Client ID of the Azure app registration used for Microsoft Entra authentication. |
| `azure_tenant_id` | String | With `AzureIAM` | Azure tenant ID of the app registration. |

> [!TIP]
> With `AWSIAM`, Estuary assumes the `aws_role_arn` role, which needs `rds-db:connect` on the database user, see the [AWS IAM guide](https://docs.estuary.dev/guides/iam-auth/aws/). IAM database authentication must be enabled on the cluster or instance. On Aurora, replication connections also need `rds.iam_auth_for_replication = 1`, see [IAM authentication for logical replication](https://docs.aws.amazon.com/AmazonRDS/latest/AuroraUserGuide/AuroraPostgreSQL.Replication.Logical.IAM-auth.html). The connector builds a short-lived RDS authentication token from the assumed role, so there's no password to rotate. RDS only accepts a token built for its own endpoint: when `address` is a PrivateLink endpoint or a load balancer, set `aws_rds_endpoint` to the cluster or instance endpoint.
>
> With `GCPIAM` or `AzureIAM`, connections use TLS (`sslmode = require`) unless `advanced.sslmode` says otherwise.

### `config.discovery_filters`

| Attribute | Type | Required | Description |
|---|---|---|---|
| `include_schemas` | List of Strings | No | Only discovers tables in these schemas. Combined with `advanced.discover_schemas`. |
| `exclude_schemas` | List of Strings | No | Never discovers tables in these schemas. |
| `table_patterns` | List of Strings | No | Only discovers tables matching at least one of these glob patterns, using `*` and `?` as wildcards. A pattern with a `.` matches `schema.table` (e.g., `public.orders_*`), a pattern without one matches the table name in any schema. |
| `discover_unpublished_tables` | Bool | No | Also discovers the tables missing from the publication, adding them to it at capture time when the user has the permissions to. Combined with `advanced.discover_unpublished_tables`. |

> [!TIP]
> With auto discovery enabled, a table these filters stop matching is deactivated the next time discovery runs.

### `config.network_tunnel`

| Attribute | Type | Required | Description |
|---|---|---|---|
| `ssh_forwarding` | Object | No | SSH server tunneling the connection to the database. |
| `ssh_forwarding.ssh_endpoint` | String | Yes | Endpoint of the SSH server, in the form `ssh://user@hostname[:port]`. The plan rejects a password in it, such as `user:password@`, as state and logs would hold it in plain text: authenticate with `private_key`. A password found in the live value shows as `***`. |
| `ssh_forwarding.private_key` | String | Yes | Private key used to connect to the SSH server. Write-only, see the note above. |
| `ssh_forwarding.private_key_hash` | String | Read-only | Salted hash of `private_key`, used to detect when it changes. |
| `ssh_forwarding.known_hosts` | String | Without `skip_host_key_verification = true` | Host keys of the SSH server the connector verifies it against, in OpenSSH `known_hosts` format, one per line, as `ssh-keyscan` prints them (e.g., `[bastion.example.com]:2222 ssh-ed25519 AAAA...`). Every line must be a host key entry, a comment or blank, with at least one entry. Leave it out rather than empty or blank. Set `known_hosts` or `skip_host_key_verification = true`, not both. |
| `ssh_forwarding.skip_host_key_verification` | Bool | Without `known_hosts` | Connects without verifying the host key of the SSH server, which leaves the connection open to man-in-the-middle attacks. Set `skip_host_key_verification = true` or `known_hosts`, not both; `false` is the same as leaving it out. |

> [!TIP]
> The plan requires exactly one of `known_hosts` or `skip_host_key_verification = true` when `ssh_endpoint` is set, as the connector does when the task is published. `known_hosts` must contain at least one valid host key entry, and every other line must be a comment or blank. Leave `known_hosts` out rather than setting it empty or blank: the connector reads that as unset, and the plan rejects it. A task that ran before host keys were required may skip verification through a setting Estuary keeps in the task's sops metadata, which an import or refresh doesn't show: set `known_hosts` to verify the SSH server, or `skip_host_key_verification = true` to keep skipping it.

### `config.advanced`

| Attribute | Type | Required | Description |
|---|---|---|---|
| `publication_name` | String | No | PostgreSQL publication to replicate from. Defaults to `flow_publication`. |
| `slot_name` | String | No | PostgreSQL replication slot to replicate from. Defaults to `flow_slot`. Each capture of the same database needs its own slot. |
| `watermarks_table` | String | No | Table the connector writes watermarks to during backfills, in `schema.table` form. Defaults to `public.flow_watermarks`. |
| `read_only_capture` | Bool | No | Runs without writing to the database, so no watermarks table is needed. At least one captured table, or a heartbeat table you add to the capture, must then change every few minutes, or WAL retention can grow without bound. See [Read-Only Captures](https://docs.estuary.dev/reference/Connectors/capture-connectors/PostgreSQL/#read-only-captures). |
| `skip_backfills` | String | No | Comma-separated list of tables not to backfill, each as `schema.table`. |
| `backfill_chunk_size` | Number | No | Number of rows fetched in a single backfill query. Defaults to `50000`. |
| `min_backfill_xid` | String | No | Only backfills the rows whose `xmin` transaction ID is greater than this one in a 32-bit modular comparison, as digits only (e.g., `123456`). Reduces the rows a backfill captures again, though the table is still scanned. |
| `sslmode` | String | No | Overrides the PostgreSQL `sslmode` connection parameter: `disable`, `allow`, `prefer`, `require`, `verify-ca` or `verify-full`. |
| `statement_timeout` | String | No | Statement timeout of the connector's queries: `30s`, `1m`, `2m`, `5m`, `30m`, or `0` to disable it. Defaults to `2m` when unset. |
| `discover_schemas` | List of Strings | No | Only discovers tables in these schemas. Prefer `discovery_filters.include_schemas`. |
| `discover_unpublished_tables` | Bool | No | Same as `discovery_filters.discover_unpublished_tables`. |
| `capture_as_partitions` | Bool | No | Discovers and captures each partition of a partitioned table separately, instead of the whole table under its root. Requires a publication created without `publish_via_partition_root`. |
| `rediscovery_interval` | String | No | How often the running capture checks for schema changes and new tables, as a number and one unit (`ms`, `s`, `m` or `h`) from `1m` to `8760h`, such as `15m` or `1h`. Defaults to `15m`. |
| `source_tag` | String | No | Value added as the `tag` property of each document's source metadata. |
| `feature_flags` | String | No | Connector settings for edge cases and experimental features, see [Feature Flags](https://docs.estuary.dev/guides/advanced-usage/feature-flags/). Intended for Estuary internal use: change them only as directed by Estuary support. |
| `discover_only_published` | Bool | No | Deprecated and has no effect, kept for existing captures. |

### `bindings`

| Attribute | Type | Required | Description |
|---|---|---|---|
| `resource` | Object | Yes | Table the binding captures. See [`bindings.resource`](#bindingsresource). |
| `target` | String | No | Estuary collection the data is captured into. A binding without it keeps its current collection. A new one gets the collection the connector discovery names, which `terraform plan` runs against the source (e.g., `acmeCo/aurora/public/users`), see [Bindings](../../../docs/guides/bindings.md). |
| `disable` | Bool | No | Stops capturing the table while keeping the binding in the capture. |
| `backfill` | Object | No | Backfill control of the binding. See [`bindings.backfill`](#bindingsbackfill). |
| `name` | String | Read-only | Collection of the binding, shown in every plan so you can tell which binding changes. |
| `resource_path` | List of String | Read-only | Resource path Estuary identifies the binding by, such as its schema and table, as in the dashboard. See [Bindings](../../../docs/guides/bindings.md). |

### `bindings.backfill`

Backfill control of the binding. See [Backfill Control](../../../docs/guides/backfills.md#backfill-control).

| Attribute | Type | Required | Description |
|-----------|------|----------|-------------|
| `trigger` | Number | No | Set or raise it to backfill the binding: capture the whole table again from the start. Setting it on a binding Estuary doesn't have yet, when the capture is created, or in the first apply after an import, backfills nothing, while setting it on an existing binding Terraform takes over backfills it. At least 1, can't be lowered, and can't be set or raised on a disabled binding. See [Backfill Control](../../../docs/guides/backfills.md#backfill-control). |
| `strategy` | String | No | Overrides the capture's `backfill.strategy` for this binding: `incremental` captures again into the existing collection, `dataflowReset` resets the collection instead, backfilling its materializations and truncating their tables. Changing it alone publishes nothing. |
| `mode` | String | No | How the table is backfilled: `Normal` emits every change right away, `Precise` holds back changes to rows the backfill hasn't reached yet, `Only Changes` skips the backfill, and `Without Primary Key` backfills tables without a primary key. Unset lets the connector choose. Changing it requires a backfill: in the same change, set or raise `trigger`, or set or raise the capture's, which backfills every enabled binding. See [Backfill Modes](https://docs.estuary.dev/reference/backfilling-data/#resource-configuration-backfill-modes). |

### `bindings.resource`

| Attribute | Type | Required | Description |
|---|---|---|---|
| `namespace` | String | Yes | Schema of the captured table. |
| `stream` | String | Yes | Name of the captured table. |
| `priority` | Number | No | Backfill priority. Bindings with the highest priority are backfilled completely before the others. Defaults to `0`, negative values backfill after the others. |
| `primary_key` | List of Strings | No | Columns used to order the backfill and merge changes, overriding the collection key. Rarely needed. |
| `advanced` | Object | No | Rarely needed options of the binding. |
| `advanced.additional_backfill_filter` | String | No | SQL filter clause applied to every backfill query of the table, so the rows it excludes are never backfilled. It can't be used with the `Precise` mode, and combines with `config.advanced.min_backfill_xid`. Setting or changing it requires a backfill of the binding. Contact Estuary support before using it. |

## Data Source

`data "estuary_source_postgres"`, `data "estuary_source_aurora_postgres"` and `data "estuary_source_rds_postgres"` read every live binding of a capture by name: the declared ones, those discovery (`auto_discover`) adds and those added in the dashboard. Terraform doesn't manage live bindings, so the resource neither stores them nor shows them in plans: read them here, for a capture of this configuration or one managed elsewhere:

```hcl
# A capture of this configuration
data "estuary_source_aurora_postgres" "source" {
  name = estuary_source_aurora_postgres.source.name
}

# A capture managed elsewhere
data "estuary_source_aurora_postgres" "other" {
  name = "aurora"
}
```

| Attribute | Type | Required | Description |
|---|---|---|---|
| `name` | String | Yes | Capture name, as in the resource: the provider `tenant` is added in front and the connector name of the resource at the end, unless they're already there. |
| `live_bindings` | List of Objects | Read-only | Every live binding of the capture, with the attributes of [`bindings`](#bindings). |

> [!NOTE]
> See [Bindings](../../../docs/guides/bindings.md) for when the data source is read and how to use it.
