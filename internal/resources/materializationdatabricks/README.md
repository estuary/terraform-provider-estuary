# estuary_materialization_databricks

[Back to the provider documentation](../../../README.md)

This resource manages a [Databricks](https://docs.estuary.dev/reference/Connectors/materialization-connectors/databricks/) materialization connector. Each binding materializes one Estuary collection into a Delta table of a Unity Catalog, which the connector creates. The connector stages each transaction in a Unity Catalog volume and applies it through a SQL warehouse: standard bindings merge it into the table, one row per key, and [delta updates](https://docs.estuary.dev/reference/Connectors/materialization-connectors/databricks/#delta-updates) bindings append it.

| Default image | Connector name |
|---|---|
| `ghcr.io/estuary/materialize-databricks:v3` | `materialize-databricks` |

## Table of Contents

- [Example Usage](#example-usage)
- [Importing](#importing)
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

A materialization authenticating as a service principal, syncing every 15 minutes on weekday business hours, with one table in another schema and one delta updates table:

```hcl
variable "databricks_client_id" {
  type      = string
  sensitive = true
}

variable "databricks_client_secret" {
  type      = string
  sensitive = true
}

resource "estuary_materialization_databricks" "lakehouse" {
  name = "lakehouse"

  config = {
    address      = "dbc-abcdef12-3456.cloud.databricks.com"
    http_path    = "/sql/1.0/warehouses/abcdef1234567890"
    catalog_name = "main"
    schema_name  = "estuary"

    credentials = {
      auth_type     = "OAuth2 M2M"
      client_id     = var.databricks_client_id
      client_secret = var.databricks_client_secret
    }

    sync_schedule = {
      sync_frequency         = "15m"
      timezone               = "America/New_York"
      fast_sync_start_time   = "09:00"
      fast_sync_stop_time    = "17:00"
      fast_sync_enabled_days = "M-F"
    }
  }

  bindings = [
    {
      source   = "acmeCo/mongodb/shop/users"
      resource = { table = "users" }
    },
    {
      source = "acmeCo/mongodb/shop/orders"
      resource = {
        table                       = "orders"
        schema                      = "sales"
        additional_table_create_sql = "ALTER TABLE sales.orders SET TBLPROPERTIES ('delta.enableChangeDataFeed' = 'true')"
      }

      fields = {
        recommended = "1"
        exclude     = ["internal_notes"]
      }
    },
    {
      source     = "acmeCo/mongodb/shop/events"
      not_before = "2026-01-01T00:00:00Z"
      resource = {
        table         = "events"
        delta_updates = true
      }
    },
  ]
}
```

With `tenant = "acmeCo/"` set on the provider, this creates the materialization `acmeCo/lakehouse/materialize-databricks`.

A materialization following a capture with a personal access token, so its new collections are materialized as they're added, with hard deletes and a dbt Cloud job triggered after new data lands:

```hcl
variable "databricks_token" {
  type      = string
  sensitive = true
}

variable "dbt_api_key" {
  type      = string
  sensitive = true
}

resource "estuary_materialization_databricks" "raw" {
  name = "raw"

  source = {
    capture            = "acmeCo/aurora/source-amazon-aurora-postgres"
    fields_recommended = "1"
  }

  target_naming = {
    strategy = "matchSourceStructure"
  }

  config = {
    address      = "dbc-abcdef12-3456.cloud.databricks.com"
    http_path    = "/sql/1.0/warehouses/abcdef1234567890"
    catalog_name = "main"
    schema_name  = "raw"
    hard_delete  = true

    credentials = {
      auth_type             = "PAT"
      personal_access_token = var.databricks_token
    }

    dbt_job_trigger = {
      job_id     = "12345"
      account_id = "67890"
      api_key    = var.dbt_api_key
      access_url = "https://cloud.getdbt.com"
      mode       = "skip"
      interval   = "1h"
    }
  }

  bindings = [
    {
      source   = "acmeCo/aurora/public/orders"
      resource = { table = "orders" }
    },
  ]
}
```

> [!NOTE]
> `personal_access_token`, `client_id`, `client_secret` and `api_key` are [write-only](https://developer.hashicorp.com/terraform/language/resources/ephemeral#write-only-arguments) attributes: Terraform never stores them in state or shows them in plans, and keeps only a salted hash of each to detect changes. See [Secrets](../../../docs/guides/secrets.md).

## Importing

```bash
terraform import estuary_materialization_databricks.lakehouse acmeCo/lakehouse/materialize-databricks
```

Set `name` with the tenant in the configuration, such as `acmeCo/lakehouse`, as the import stores it. Without the tenant, the first plan shows a change to `name`. Applying it only rewrites `name` in state and publishes nothing.

Secrets and bindings aren't imported, see [Existing Pipelines](../../../docs/guides/existing-pipelines.md). A configuration that matches the live endpoint and sets none of its secrets plans no changes, and applies keep the secrets Estuary holds. Once the configuration sets a secret or changes the endpoint, the apply publishes the endpoint with the secrets the configuration sets, so set all of them then. `config.dbt_job_trigger` requires its `api_key`, so a materialization with a dbt trigger always takes that path.

A materialization on the `:v2` image imports too, with `image = "ghcr.io/estuary/materialize-databricks:v2"` in the configuration. That image has no `OAuth2 M2M` credentials and no `additional_table_create_sql`. It also has two options the resource doesn't manage, which the import names in a warning:

- `config.advanced.updateDelay` stays live until an apply publishes the endpoint, which removes it. Use `config.sync_schedule` instead.
- `config.dbt_job_trigger.account_prefix` is required on `:v2`, so an apply that publishes the endpoint fails there. Move the materialization to `:v3` to manage its dbt trigger.

## Attributes

| Attribute | Type | Required | Description |
|---|---|---|---|
| `name` | String | Yes | Materialization name (e.g., `warehouse`). The provider `tenant` is added in front and `/materialize-databricks` at the end, unless they're already there. |
| `catalog_name` | String | Read-only | Catalog name the materialization was created or imported under, with the tenant and connector name. Refreshes and deletions address it, so a provider `tenant` change replaces the materialization. |
| `data_plane` | String | No | Data plane the materialization runs in (e.g., `ops/dp/public/example-data-plane`), defaulting to the provider `data_plane` when the materialization is created. Estuary can't move a live materialization, so setting another data plane than it runs in fails the plan. See [Use Several Data Planes](../../../docs/guides/multiple-environments.md#use-several-data-planes). |
| `image` | String | No | Connector image. Defaults to `ghcr.io/estuary/materialize-databricks:v4`, and only its tag can change. See [Connector Versions](../../../docs/guides/task-settings.md#connector-versions). |
| `source` | Object | No | Settings of the bindings Estuary adds, optionally following a capture. See [`source`](#source). |
| `target_naming` | Object | No | How Estuary names the tables of the bindings it adds. A change only names the bindings added from then on: existing ones keep their schema and table. See [`target_naming`](#target_naming). |
| `on_incompatible_schema_change` | String | No | What an automated change, such as a capture discovery, does when it's incompatible with a materialized table: `backfill` (default) backfills the affected bindings, `disableBinding` disables them, `disableTask` disables the materialization, and `abort` stops the automated change. Bindings can override it. See [Schema Evolution](https://docs.estuary.dev/concepts/advanced/evolutions/#what-do-schema-evolutions-do). |
| `config` | Object | Yes | SQL warehouse, authentication, default schema and schedule of the materialization. See [`config`](#config). |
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
| `strategy` | String | Yes | How added bindings name their schema and table from their collection (e.g., `acmeCo/aurora/public/orders`): `matchSourceStructure` keeps the source schema and table (`public.orders`), `singleSchema` puts every table in `schema` (`<schema>.orders`), and `prefixTableNames` puts every table in `schema` with the source schema as table prefix (`<schema>.public_orders`). |
| `schema` | String | No | Schema of every table, with `singleSchema` and `prefixTableNames`. |
| `skip_common_defaults` | Bool | No | With `prefixTableNames`, doesn't prefix the common default schemas `public` and `dbo` (`orders` instead of `public_orders`). Defaults to `false`. |
| `schema_template` | String | No | With `matchSourceStructure`, template of the schema name around `{{schema}}` (e.g., `raw_{{schema}}`). |
| `table_template` | String | No | Template of the table name around `{{table}}` (e.g., `{{table}}_v2`). |

> [!TIP]
> Changing `target_naming` only affects the bindings added afterwards, never the existing ones. See [Target Resource Naming Conventions](https://docs.estuary.dev/concepts/materialization/#target-resource-naming-conventions).

### `config`

| Attribute | Type | Required | Description |
|---|---|---|---|
| `address` | String | Yes | Host of the SQL warehouse, as `host[:port]` (e.g., `dbc-abcdef12-3456.cloud.databricks.com`). The port defaults to `443`. The plan rejects credentials in it, such as `user:password@` or a password, token, API key or signature option, as state and logs would hold them in plain text. Credentials found in the live value show as `***`. |
| `http_path` | String | Yes | HTTP path of the SQL warehouse (e.g., `/sql/1.0/warehouses/abcdef1234567890`), from its connection details. |
| `catalog_name` | String | Yes | Unity Catalog to materialize into. |
| `schema_name` | String | Yes | Schema of the bound tables, unless a binding sets its own, and of the materialization metadata tables. The connector's own default is `default`. |
| `hard_delete` | Bool | No | Deletes rows from the destination when they're deleted in the source. Otherwise, the `_meta/op` column marks deleted rows (soft delete). Defaults to `false`. |
| `credentials` | Object | Yes | How the connector authenticates with Databricks. See [`config.credentials`](#configcredentials). |
| `sync_schedule` | Object | No | When and how often transactions run. See [`config.sync_schedule`](#configsync_schedule). |
| `dbt_job_trigger` | Object | No | Triggers a dbt Cloud job when new data is materialized. See [`config.dbt_job_trigger`](#configdbt_job_trigger). |
| `advanced` | Object | No | Options for advanced users, rarely needed. See [`config.advanced`](#configadvanced). |

> [!TIP]
> The connector needs a Unity Catalog, a SQL warehouse, and a user or service principal that can use both and create tables in the schema. See [Prerequisites](https://docs.estuary.dev/reference/Connectors/materialization-connectors/databricks/#prerequisites).

### `config.credentials`

| Attribute | Type | Required | Description |
|---|---|---|---|
| `auth_type` | String | Yes | Authentication method: `PAT` (personal access token) or `OAuth2 M2M` (the client ID and secret of a service principal). Only the attributes of the selected method are used. |
| `personal_access_token` | String | With `PAT` | Personal access token with access to the SQL warehouse. Write-only, see the note above. |
| `personal_access_token_hash` | String | Read-only | Salted hash of `personal_access_token`, used to detect when it changes. |
| `client_id` | String | With `OAuth2 M2M` | OAuth2 client ID of the Databricks service principal. Write-only, see the note above. |
| `client_id_hash` | String | Read-only | Salted hash of `client_id`, used to detect when it changes. |
| `client_secret` | String | With `OAuth2 M2M` | OAuth2 client secret of the Databricks service principal. Write-only, see the note above. |
| `client_secret_hash` | String | Read-only | Salted hash of `client_secret`, used to detect when it changes. |

> [!TIP]
> Use `OAuth2 M2M` with a service principal, so the materialization doesn't depend on one person's token. It requires an image tag of `v3` or later.

### `config.sync_schedule`

| Attribute | Type | Required | Description |
|---|---|---|---|
| `sync_frequency` | String | No | How often transactions run once the materialization is caught up: `0s`, `30s`, `1m`, `2m30s`, `5m`, `15m`, `20m`, `30m`, `1h`, `2h` or `4h`. It applies all day, every day, unless the fast sync window and days limit it. Defaults to `30m`. |
| `timezone` | String | No | Timezone of the fast sync window and days, as an IANA name (e.g., `America/New_York`) or a `+HH:MM` offset. |
| `fast_sync_start_time` | String | No | Time of day, as `HH:MM` (e.g., `09:00`), when transactions start running at `sync_frequency`. Before it they run every 4 hours. |
| `fast_sync_stop_time` | String | No | Time of day, as `HH:MM` (e.g., `17:00`), when transactions stop running at `sync_frequency`. After it they run every 4 hours. |
| `fast_sync_enabled_days` | String | No | Days when `sync_frequency` applies, such as `M-F`, `M,W,F` or `Su-T,Th-S`. On other days transactions run every 4 hours. Defaults to every day. |

> [!TIP]
> The schedule only applies once the materialization is caught up: backfills run as fast as possible. A longer `sync_frequency` starts the SQL warehouse less often, which lowers Databricks costs, and `0s` gives the lowest latency. A changed configuration only takes effect once the outstanding transactions complete, which can take up to twice `sync_frequency`. See [Materialization Sync Schedule](https://docs.estuary.dev/reference/materialization-sync-schedule/).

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
| `resource_path` | List of String | Read-only | Resource path Estuary identifies the binding by, such as its schema and table, as in the dashboard. See [Bindings](../../../docs/guides/bindings.md). |

### `bindings.backfill`

Backfill control of the binding. See [Backfill Control](../../../docs/guides/backfills.md#backfill-control).

| Attribute | Type | Required | Description |
|-----------|------|----------|-------------|
| `trigger` | Number | No | Set or raise it to backfill the binding: truncate the table and materialize the whole collection again. Setting it on a binding Estuary doesn't have yet, when the materialization is created, or in the first apply after an import, backfills nothing, while setting it on an existing binding Terraform takes over backfills it. At least 1, can't be lowered, and can't be set or raised on a disabled binding. See [Backfill Control](../../../docs/guides/backfills.md#backfill-control). |

> [!TIP]
> A backfill truncates the table, keeping its table properties. It drops and creates the table again instead when the same publication changes a field type incompatibly or the collection key. See [Schema changes during backfill](https://docs.estuary.dev/reference/backfilling-data/#schema-changes-during-backfill).

### `bindings.resource`

| Attribute | Type | Required | Description |
|---|---|---|---|
| `table` | String | Yes | Databricks table to materialize into. Changing it on an existing binding moves it to a new table, which the connector backfills from the start of the collection, leaving the old table in place. |
| `schema` | String | No | Schema of the table, overriding `config.schema_name`. Omitted, it keeps the live one, and a new binding gets the one `target_naming` names, as in the dashboard, or the endpoint default without `target_naming`. Changing it on an existing binding moves it to a new table, which the connector backfills from the start of the collection, leaving the old table in place. |
| `delta_updates` | Bool | No | Appends the changes of each transaction instead of merging them into one row per key. Defaults to `false`, see [Delta Updates](https://docs.estuary.dev/reference/Connectors/materialization-connectors/databricks/#delta-updates). Switching it from `true` to `false` requires a backfill: in the same change, set or raise `backfill.trigger`, or set or raise the materialization's, which backfills every enabled binding, or the plan fails. |
| `additional_table_create_sql` | String | No | SQL statements the connector runs after it creates the table, such as an `ALTER TABLE` setting table properties. Requires an image tag of `v3` or later. |

> [!TIP]
> Switching a binding from delta updates back to standard updates requires a backfill: in the same change, set or raise its `backfill.trigger`, or set or raise the materialization's, which backfills every enabled binding. The plan fails otherwise. See [Backfill Control](../../../docs/guides/backfills.md#backfill-control).

### `bindings.fields`

| Attribute | Type | Required | Description |
|---|---|---|---|
| `recommended` | String | Yes | Depth of the fields selected by default: `"0"` selects only the root document and the required fields, such as the collection key, `"1"` the top-level fields, `"2"` the second-level fields too, and so on, and `"unlimited"` every field. |
| `require` | Set of Strings | No | Fields always materialized, whatever `recommended` selects. |
| `exclude` | List of Strings | No | Fields never materialized. |
| `group_by` | List of Strings | No | Fields keying the table instead of the collection key. Only fields with a scalar type (boolean, integer or string) can be keys, and changing them backfills the binding. See [Group-by keys](https://docs.estuary.dev/guides/customize-materialization-fields/#group-by-keys). |

See [Field Selection](../../../docs/guides/bindings.md#field-selection) for examples and how `flow_document` is selected.

