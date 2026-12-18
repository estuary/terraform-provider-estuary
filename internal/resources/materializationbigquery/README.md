# estuary_materialization_bigquery

[Back to the provider documentation](../../../README.md)

This resource materializes Estuary collections into Google BigQuery tables. The connector stages data in Google Cloud Storage. Use the same location for the bucket and all destination datasets, including any dataset a binding overrides. See the [BigQuery connector setup guide](https://docs.estuary.dev/reference/Connectors/materialization-connectors/BigQuery/) for permissions and prerequisites.

| Default image | Connector name |
|---|---|
| `ghcr.io/estuary/materialize-bigquery:v3` | `materialize-bigquery` |

## Table of Contents

- [Example Usage](#example-usage)
- [Attributes](#attributes)
  - [`source`](#source)
  - [`target_naming`](#target_naming)
  - [`config`](#config)
  - [`config.credentials`](#configcredentials)
  - [`config.sync_schedule`](#configsync_schedule)
  - [`config.dbt_job_trigger`](#configdbt_job_trigger)
  - [`config.advanced`](#configadvanced)
  - [`backfill`](#backfill)
  - [`bindings`](#bindings)
  - [`bindings.backfill`](#bindingsbackfill)
  - [`bindings.resource`](#bindingsresource)
  - [`bindings.fields`](#bindingsfields)

## Example Usage

The first example uses a service account key. Each sync merges orders into `analytics.orders` and appends changes to `history.orders`. The history table uses the order's `created_at` timestamp for daily partitions.

When the same collection feeds identically named tables in different datasets, set `dataset` on both bindings. This lets Terraform record both resource paths on the first apply. Otherwise the default dataset's path can stay empty until the next refresh.

```hcl
variable "bigquery_credentials_json" {
  type      = string
  sensitive = true
  ephemeral = true
}

# Keep the latest order in analytics and append changes to a partitioned history table.
resource "estuary_materialization_bigquery" "warehouse" {
  name = "warehouse"

  config = {
    project_id         = "acmeco-data"
    billing_project_id = "acmeco-billing"
    region             = "us-central1"
    dataset            = "analytics"
    bucket             = "acmeco-staging"
    bucket_path        = "estuary/warehouse"

    credentials = {
      auth_type        = "CredentialsJSON"
      credentials_json = var.bigquery_credentials_json
    }

    sync_schedule = {
      sync_frequency = "15m"
    }
  }

  bindings = [
    {
      source   = "acmeCo/shop/orders"
      resource = { table = "orders", dataset = "analytics" }
    },
    {
      source = "acmeCo/shop/orders"
      resource = {
        table         = "orders"
        dataset       = "history"
        delta_updates = true
        partition_by  = "DATE(created_at)"
      }
      fields = {
        recommended = "1"
        require     = ["created_at"]
      }
    },
  ]
}
```

With `tenant = "acmeCo/"` on the provider, the catalog name is `acmeCo/warehouse/materialize-bigquery`.

The second example uses Workload Identity Federation. It follows a capture and places new tables in the `raw` dataset. In `target_naming`, the `schema` attribute names a BigQuery dataset.

```hcl
resource "estuary_materialization_bigquery" "raw" {
  name = "raw"

  source = {
    capture = "acmeCo/shop/source-postgres"
  }

  target_naming = {
    strategy = "singleSchema"
    schema   = "raw"
  }

  config = {
    project_id = "acmeco-data"
    region     = "US"
    dataset    = "raw"
    bucket     = "acmeco-raw-staging"

    credentials = {
      auth_type                           = "GCPIAM"
      gcp_service_account_to_impersonate  = "loader@acmeco-data.iam.gserviceaccount.com"
      gcp_workload_identity_pool_audience = "//iam.googleapis.com/projects/123456789012/locations/global/workloadIdentityPools/acmeco/providers/estuary"
    }
  }

  bindings = [
    {
      source   = "acmeCo/shop/customers"
      resource = { table = "customers" }
    },
  ]
}
```

> [!NOTE]
> The service account JSON and dbt API key are [write-only](../../../docs/guides/secrets.md). Terraform stores a salted hash of each value to detect changes.

## Attributes

| Attribute | Type | Required | Description |
|---|---|---|---|
| `name` | String | Yes | Materialization name (e.g., `warehouse`). The provider `tenant` is added in front and `/materialize-bigquery` at the end, unless they're already there. |
| `catalog_name` | String | Read-only | Catalog name the materialization was created or imported under, with the tenant and connector name. Refreshes and deletions address it, so a provider `tenant` change replaces the materialization. |
| `data_plane` | String | No | Data plane the materialization runs in (e.g., `ops/dp/public/example-data-plane`), defaulting to the provider `data_plane` when the materialization is created. Estuary can't move a live materialization, so setting another data plane than it runs in fails the plan. See [Use Several Data Planes](../../../docs/guides/multiple-environments.md#use-several-data-planes). |
| `image` | String | No | Connector image. Defaults to `ghcr.io/estuary/materialize-bigquery:v3`, and only its tag can change. See [Connector Versions](../../../docs/guides/task-settings.md#connector-versions). |
| `source` | Object | No | Settings of the bindings Estuary adds, optionally following a capture. See [`source`](#source). |
| `target_naming` | Object | No | How Estuary names the tables of the bindings it adds. A change only names the bindings added from then on: existing ones keep their dataset and table. See [`target_naming`](#target_naming). |
| `on_incompatible_schema_change` | String | No | What an automated change, such as a capture discovery, does when it's incompatible with a materialized table: `backfill` (default) backfills the affected bindings, `disableBinding` disables them, `disableTask` disables the materialization, and `abort` stops the automated change. Bindings can override it. See [Schema Evolution](https://docs.estuary.dev/concepts/advanced/evolutions/#what-do-schema-evolutions-do). |
| `config` | Object | Yes | Project, dataset, staging bucket, authentication and schedule of the materialization. See [`config`](#config). |
| `bindings` | Set of Objects | Yes | Materialized collections, one per binding. Their order doesn't matter, as Estuary identifies a binding by its resource path, so plans show only the bindings added, removed or changed. See [`bindings`](#bindings). |
| `backfill` | Object | No | Backfill control of the whole materialization. See [`backfill`](#backfill). |
| `shards` | Dynamic | No | Shard settings of the materialization, with Estuary's own keys, e.g. `{ logLevel = "debug", disable = true }`. See [Shard Settings](../../../docs/guides/task-settings.md#shard-settings). |
| `keep_unmanaged_bindings` | Bool | No | Leaves the live bindings your configuration doesn't declare, such as those Estuary or the dashboard adds, untouched. `false` manages every binding, removing undeclared ones. Can't be `false` with `source.capture`. Defaults to `true`. A provider control Estuary never sees. See [Bindings](../../../docs/guides/bindings.md). |

### `source`

| Attribute | Type | Required | Description |
|---|---|---|---|
| `capture` | String | No | Full name of a capture whose bindings the materialization follows (e.g., `acmeCo/aurora/source-amazon-aurora-postgres`). The provider `tenant` isn't added to it. Each collection added to the capture gets a binding here, and bindings removed from the capture are kept. |
| `delta_updates` | Bool | No | Whether added bindings use delta updates. Defaults to `false`. |
| `fields_recommended` | String | No | `fields.recommended` of added bindings: `"0"`, `"1"`, `"2"`, … or `"unlimited"`, see [`bindings.fields`](#bindingsfields). Defaults to `"unlimited"`. |

> [!TIP]
> Bindings Estuary adds through `capture` get only these settings and [`target_naming`](#target_naming). Declare a binding to give it its own settings, see [Bindings](../../../docs/guides/bindings.md).

### `target_naming`

| Attribute | Type | Required | Description |
|---|---|---|---|
| `strategy` | String | Yes | How added bindings name their dataset and table from their collection (e.g., `acmeCo/aurora/public/orders`): `matchSourceStructure` keeps the source schema and table (`public.orders`), `singleSchema` puts every table in `schema` (`<schema>.orders`), and `prefixTableNames` puts every table in `schema` with the source schema as table prefix (`<schema>.public_orders`). |
| `schema` | String | No | Dataset of every table, with `singleSchema` and `prefixTableNames`. |
| `skip_common_defaults` | Bool | No | With `prefixTableNames`, doesn't prefix the common default schemas `public` and `dbo` (`orders` instead of `public_orders`). Defaults to `false`. |
| `schema_template` | String | No | With `matchSourceStructure`, template of the schema name around `{{schema}}` (e.g., `raw_{{schema}}`). |
| `table_template` | String | No | Template of the table name around `{{table}}` (e.g., `{{table}}_v2`). |

> [!TIP]
> Changing `target_naming` only affects the bindings added afterwards, never the existing ones. See [Target Resource Naming Conventions](https://docs.estuary.dev/concepts/materialization/#target-resource-naming-conventions).

### `config`

| Attribute | Type | Required | Description |
|---|---|---|---|
| `project_id` | String | Yes | Google Cloud project ID that owns the dataset. |
| `region` | String | Yes | Location shared by the staging bucket and every dataset, such as `us-central1` or `US`. |
| `dataset` | String | Yes | Default dataset for tables whose bindings omit `dataset`. |
| `bucket` | String | Yes | Cloud Storage staging bucket name without the `gs://` prefix. |
| `bucket_path` | String | No | Object name prefix within the staging bucket. |
| `billing_project_id` | String | No | Project billed for BigQuery jobs. Defaults to `project_id`. |
| `hard_delete` | Bool | No | Deletes rows when the source deletes them. By default, the `_meta/op` column marks deleted rows. |
| `credentials` | Object | Yes | Google Cloud authentication. See [`config.credentials`](#configcredentials). |
| `sync_schedule` | Object | No | When and how often transactions run. See [`config.sync_schedule`](#configsync_schedule). |
| `dbt_job_trigger` | Object | No | Triggers a dbt Cloud job when new data is materialized. See [`config.dbt_job_trigger`](#configdbt_job_trigger). |
| `advanced` | Object | No | Options for advanced users, rarely needed. See [`config.advanced`](#configadvanced). |

### `config.credentials`

| Attribute | Type | Required | Description |
|---|---|---|---|
| `auth_type` | String | Yes | Use `CredentialsJSON` for a service account key or `GCPIAM` for Workload Identity Federation. |
| `credentials_json` | String | With `CredentialsJSON` | Service account key as a JSON string. Write-only. |
| `credentials_json_hash` | String | Read-only | Salted hash of the service account JSON. |
| `gcp_service_account_to_impersonate` | String | With `GCPIAM` | Email of the service account to impersonate. |
| `gcp_workload_identity_pool_audience` | String | With `GCPIAM` | Audience of the workload identity pool provider, as shown in the second example. |

For `CredentialsJSON`, supply the key when creating a materialization or changing its endpoint. If an imported task already uses `config.credentials`, you can omit the key while keeping the endpoint unchanged.

For an older task with a top-level `credentials_json` key, set `config.credentials.auth_type = "CredentialsJSON"` and supply the key again in `config.credentials.credentials_json` on the first apply. Terraform cannot read the encrypted key to move it. The first example shows the required structure.

### `config.sync_schedule`

| Attribute | Type | Required | Description |
|---|---|---|---|
| `sync_frequency` | String | No | How often transactions run once the materialization is caught up: `0s`, `30s`, `1m`, `2m30s`, `5m`, `15m`, `20m`, `30m`, `1h`, `2h` or `4h`. It applies all day, every day, unless the fast sync window and days limit it. Defaults to `30m`. |
| `timezone` | String | No | Timezone of the fast sync window and days, as an IANA name (e.g., `America/New_York`) or a `+HH:MM` offset. |
| `fast_sync_start_time` | String | No | Time of day, as `HH:MM` (e.g., `09:00`), when transactions start running at `sync_frequency`. Before it they run every 4 hours. |
| `fast_sync_stop_time` | String | No | Time of day, as `HH:MM` (e.g., `17:00`), when transactions stop running at `sync_frequency`. After it they run every 4 hours. |
| `fast_sync_enabled_days` | String | No | Days when `sync_frequency` applies, such as `M-F`, `M,W,F` or `Su-T,Th-S`. On other days transactions run every 4 hours. Defaults to every day. |

> [!TIP]
> The schedule applies once the materialization catches up. Backfills run as fast as possible. Set `sync_frequency` to `0s` for the lowest latency. See [Materialization Sync Schedule](https://docs.estuary.dev/reference/materialization-sync-schedule/).

### `config.dbt_job_trigger`

| Attribute | Type | Required | Description |
|---|---|---|---|
| `job_id` | String | Yes | ID of the dbt job to trigger. |
| `account_id` | String | Yes | ID of the dbt account. |
| `api_key` | String | Yes | dbt API key used to trigger the job. Write-only, see the note above. |
| `api_key_hash` | String | Read-only | Salted hash of `api_key`, used to detect when it changes. |
| `access_url` | String | No | Access URL of the dbt account, found in its Account Settings (e.g., `https://cloud.getdbt.com`). It must start with `https://`. The job is only triggered when it's set. The plan rejects credentials in it, such as `user:password@` or a password, token, API key or signature option, as state and logs would hold them in plain text. Credentials found in the live value show as `***`. |
| `cause` | String | No | Message shown as the cause of each triggered run. Defaults to `Estuary`. |
| `mode` | String | No | What happens when the job is already running: `skip` doesn't trigger it (default), `replace` cancels the running job and triggers a new one, and `ignore` triggers a new one anyway. |
| `interval` | String | No | Minimum time between two triggers, which only happen after new data is materialized. Defaults to `30m`. |

### `config.advanced`

| Attribute | Type | Required | Description |
|---|---|---|---|
| `disable_field_truncation` | Bool | No | Disables truncation of materialized fields. May result in errors for documents with extremely large values or complex nested structures. |
| `no_flow_document` | Bool | No | Stops requiring the `flow_document` field in bindings with standard updates. Defaults to `false`, see [Field Selection](../../../docs/guides/bindings.md#field-selection). |
| `feature_flags` | String | No | Connector settings for edge cases and experimental features, see [Feature Flags](https://docs.estuary.dev/guides/advanced-usage/feature-flags/). Intended for Estuary internal use: change them only as directed by Estuary support. |

### `backfill`

Backfill control of the whole materialization, as the dashboard's **Backfill** button under **Source Collections → Advanced options**. See [Backfill Control](../../../docs/guides/backfills.md#backfill-control).

| Attribute | Type | Required | Description |
|---|---|---|---|
| `trigger` | Number | No | Set or raise it to backfill every enabled binding of the materialization, those Estuary adds through `source.capture` included: each table is truncated and materialized again from its collection. Disabled bindings are skipped. Setting it when the materialization is created, or in the first apply after its import, backfills nothing. At least 1, and can't be lowered. See [Backfill Control](../../../docs/guides/backfills.md#backfill-control). |

### `bindings`

| Attribute | Type | Required | Description |
|---|---|---|---|
| `source` | String | Yes | Estuary collection the binding materializes (e.g., `acmeCo/mongodb/shop/orders`). The provider `tenant` isn't added to it. Changing it keeps the binding, which Estuary identifies by its resource path, see [Bindings](../../../docs/guides/bindings.md). |
| `not_before` | String | No | Materializes only the documents published at or after this RFC 3339 time (e.g., `2026-01-01T00:00:00Z`). It's only a filter: changing it doesn't reprocess the documents already read. See [Time Travel](https://docs.estuary.dev/reference/time-travel/). |
| `not_after` | String | No | Materializes only the documents published before this RFC 3339 time. Like `not_before`, it's only a filter. |
| `resource` | Object | Yes | Table the collection is materialized into. See [`bindings.resource`](#bindingsresource). |
| `fields` | Object | No | Collection fields materialized as columns. Omit it to keep the binding's live selection, such as one set in the dashboard: the provider keeps it in state without showing a diff, until you set `fields` yourself. A new binding without `fields` gets Estuary's default, `recommended = "unlimited"` (`recommended: true` in the spec). See [`bindings.fields`](#bindingsfields). |
| `disable` | Bool | No | Stops materializing the collection while keeping the binding. Defaults to `false`. |
| `priority` | Number | No | Processing order among bindings: when priorities differ, all ready documents of a higher-priority binding are processed before any of a lower one. Defaults to `0` and can be negative, such as `-1` for a binding with a large backlog. See [Processing order](https://docs.estuary.dev/concepts/materialization/#processing-order). |
| `backfill` | Object | No | Backfill control of the binding. See [`bindings.backfill`](#bindingsbackfill). |
| `on_incompatible_schema_change` | String | No | Overrides the materialization's `on_incompatible_schema_change` for this binding: `backfill`, `disableBinding`, `disableTask` or `abort`. |
| `name` | String | Read-only | Collection of the binding, shown in every plan so you can tell which binding changes. |
| `resource_path` | List of String | Read-only | Resource path Estuary identifies the binding by, including its project, dataset and table, as in the dashboard. See [Bindings](../../../docs/guides/bindings.md). |

### `bindings.backfill`

Backfill control of the binding. See [Backfill Control](../../../docs/guides/backfills.md#backfill-control).

| Attribute | Type | Required | Description |
|-----------|------|----------|-------------|
| `trigger` | Number | No | Set or raise it to backfill the binding: truncate the table and materialize the whole collection again. Setting it on a binding Estuary doesn't have yet, when the materialization is created, or in the first apply after an import, backfills nothing, while setting it on an existing binding Terraform takes over backfills it. At least 1, can't be lowered, and can't be set or raised on a disabled binding. See [Backfill Control](../../../docs/guides/backfills.md#backfill-control). |

### `bindings.resource`

| Attribute | Type | Required | Description |
|---|---|---|---|
| `table` | String | Yes | BigQuery table name. The provider matches dataset and table names case-sensitively. |
| `dataset` | String | No | Dataset for this table in `config.region`. If omitted, the binding keeps its live dataset. New bindings use `target_naming` when configured and otherwise use `config.dataset`. |
| `delta_updates` | Bool | No | Appends changes instead of merging them into one row per key. Defaults to `false`. Switching from `true` to `false` requires a backfill. |
| `partition_by` | String | No | BigQuery `PARTITION BY` expression such as `DATE(created_at)`. Include the referenced column in field selection. Changing the expression requires a backfill that drops and re-creates the table. |

Changing the table or dataset moves the binding to a new table. The connector reads the collection from the beginning and leaves the previous table in place.

For a change that requires a backfill, set or raise `bindings.backfill.trigger` in the same change. To backfill every enabled binding, use the materialization's `backfill.trigger` instead. See [Backfill Control](../../../docs/guides/backfills.md#backfill-control).

### `bindings.fields`

| Attribute | Type | Required | Description |
|---|---|---|---|
| `recommended` | String | Yes | Depth of the fields selected by default: `"0"` selects only the root document and the required fields, such as the collection key, `"1"` the top-level fields, `"2"` the second-level fields too, and so on, and `"unlimited"` every field. |
| `require` | Set of Strings | No | Fields always materialized, whatever `recommended` selects. |
| `exclude` | List of Strings | No | Fields never materialized. |
| `group_by` | List of Strings | No | Fields keying the table instead of the collection key. Only fields with a scalar type (boolean, integer or string) can be keys, and changing them backfills the binding. See [Group-by keys](https://docs.estuary.dev/guides/customize-materialization-fields/#group-by-keys). |

See [Field Selection](../../../docs/guides/bindings.md#field-selection) for examples and how `flow_document` is selected.
