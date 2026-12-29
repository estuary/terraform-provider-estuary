# Changelog

User-facing changes to the Estuary Terraform provider, newest first. Each release lists its changes under BREAKING CHANGES, FEATURES, ENHANCEMENTS, BUG FIXES and NOTES, following the [Terraform provider changelog convention](https://developer.hashicorp.com/terraform/plugin/best-practices/versioning#changelog-specification). Changes not yet released go under Unreleased. BUG FIXES lists only fixes to behavior a release shipped: a fix to a change still under Unreleased updates that change's entry instead.

## Unreleased

BREAKING CHANGES:

* resource/estuary_source_postgres, estuary_source_mysql, estuary_source_mongodb, estuary_source_amazon_documentdb, estuary_source_mysql_batch, estuary_source_redshift_batch, estuary_materialization_postgres, estuary_materialization_mysql (and their Aurora and RDS variants): The plan rejects an SSH tunnel with an `ssh_endpoint` unless it sets exactly one of `known_hosts` or `skip_host_key_verification = true`, and a set `known_hosts` has host key entries, with every other line a comment or blank, as the connectors require since December 17, 2026. An empty or blank `known_hosts`, which the connectors read as unset, is rejected even beside `skip_host_key_verification = true`, so a configuration that set one, such as from a variable that defaults to `""`, leaves the attribute out instead. A task that ran before then may skip verification through a setting Estuary keeps in the task's sops metadata, which an import doesn't show, so a configuration that sets neither attribute needs `known_hosts` to verify the SSH server, or `skip_host_key_verification = true` to keep skipping it. Terraform validates the configuration in every command that reads it, `destroy` included, so a tunnel that breaks the rule blocks them until it's fixed.

FEATURES:

* **New Backend:** `backend = "graphql"`, or `ESTUARY_BACKEND=graphql`, makes the provider call Estuary's GraphQL API instead of running `flowctl`, which then doesn't need to be installed. `flowctl` stays the default. Both backends use the same configuration, token and state, so switching alone plans no changes.

ENHANCEMENTS:

* `resource/estuary_source_postgres`, `resource/estuary_source_aurora_postgres`, `resource/estuary_source_rds_postgres`: Add `credentials.aws_rds_endpoint`, the RDS or Aurora endpoint the connector generates its AWS IAM tokens for when `address` points at a PrivateLink endpoint or a load balancer.

BUG FIXES:

* `provider`: Errors and logs mask a secret holding quotes, backslashes or line breaks, such as a service account key, when the message quotes it as JSON inside other JSON, and the private key of a service account key when the message quotes only that.

## 0.1.3 (December 21, 2026)

FEATURES:

* **New Resource:** `estuary_materialization_bigquery`
* **New Resource:** `estuary_materialization_clickhouse`

NOTES:

* `resource/estuary_materialization_bigquery` and `resource/estuary_materialization_clickhouse`: Table names, and BigQuery dataset names, are case-sensitive, so `Orders` and `orders` are two tables. Changing only the case of a binding's table moves it to a new table, which the connector backfills from the start of the collection.
* `resource/estuary_materialization_bigquery`: Importing a materialization whose live config keeps the service account key at the top level needs the key again under `config.credentials.credentials_json` on the first apply.
* `provider`: Built with Go 1.27.5 and updated `golang.org/x` dependencies, which fix vulnerabilities in their earlier versions.

## 0.1.2 (December 4, 2026)

FEATURES:

* **New Resource:** `estuary_materialization_databricks`
* **New Resource:** `estuary_materialization_kafka`
* **New Resource:** `estuary_source_amazon_documentdb`
* **New Resource:** `estuary_source_apple_app_store`
* **New Resource:** `estuary_source_facebook_marketing`
* **New Resource:** `estuary_source_google_play`
* **New Resource:** `estuary_source_google_search_console`
* **New Resource:** `estuary_source_http_ingest`
* **New Resource:** `estuary_source_kafka`
* **New Resource:** `estuary_source_mysql_batch`
* **New Resource:** `estuary_source_redshift_batch`
* **New Resource:** `estuary_source_salesforce`
* **New Resource:** `estuary_source_stripe`
* **New Resource:** `estuary_source_zendesk_support`
* **New Data Source:** `estuary_source_amazon_documentdb`
* **New Data Source:** `estuary_source_apple_app_store`
* **New Data Source:** `estuary_source_facebook_marketing`
* **New Data Source:** `estuary_source_google_play`
* **New Data Source:** `estuary_source_google_search_console`
* **New Data Source:** `estuary_source_http_ingest`
* **New Data Source:** `estuary_source_kafka`
* **New Data Source:** `estuary_source_mysql_batch`
* **New Data Source:** `estuary_source_redshift_batch`
* **New Data Source:** `estuary_source_salesforce`
* **New Data Source:** `estuary_source_stripe`
* **New Data Source:** `estuary_source_zendesk_support`

ENHANCEMENTS:

* resource/estuary_source_* and resource/estuary_materialization_*: Add the optional `data_plane` attribute, which sets the data plane a new capture or materialization is created in and holds the one the live task runs in. Configuring a data plane other than the live one fails the plan, as Estuary can't move a live task.
* provider: Changing `data_plane` or removing it leaves existing captures and materializations in their data plane. It applies only to those created afterwards.
* resource/estuary_source_postgres, estuary_source_mysql, estuary_source_mongodb, estuary_materialization_postgres, estuary_materialization_mysql (and their Aurora and RDS variants): Add the `known_hosts` and `skip_host_key_verification` attributes to the SSH tunnel.

BUG FIXES:

* resource/estuary_source_*: Discovery of a live capture runs on the data plane the capture runs in, not the provider one.

NOTES:

* resource/estuary_source_*: A capture whose live SSH tunnel sets `knownHosts` now imports it, and plans its removal until the configuration sets `known_hosts`.
* An import stores `name` with the tenant. A configured `name` without the tenant plans one change to `name`, which only rewrites it in state.

## 0.1.1 (November 18, 2026)

BREAKING CHANGES:

* resource/estuary_source_* and resource/estuary_materialization_*: `bindings` is a set instead of a list. Configurations keep the list syntax, and plans show only the bindings added, removed or changed. Sets have no index, so references such as `bindings[0]` must become `for` expressions.
* resource/estuary_source_* and resource/estuary_materialization_*: Imports no longer adopt live bindings. Terraform manages only the bindings the configuration declares. Applies keep the others unless `keep_unmanaged_bindings = false`.

ENHANCEMENTS:

* resource/estuary_source_*: When a binding targets a collection Estuary doesn't have yet, the apply discovers the capture and creates that collection from the discovered schema, as the dashboard does.
* resource/estuary_source_*: Discovery of a binding's default `target` runs during the apply when the configuration depends on values known only after another resource's apply.
* resource/estuary_source_* and resource/estuary_materialization_*: Setting `backfill.trigger` on a binding that Estuary already has, as Terraform takes it over, backfills it in the same apply.
* resource/estuary_source_* and resource/estuary_materialization_*: Applies keep the shard `flags` that Estuary sets and the configuration doesn't, and plans warn instead of removing them. Those flags aren't stored in state or imported.
* resource/estuary_source_*: A plan that resets a collection with `dataflowReset` lists the capture's bindings that share it.
* resource/estuary_source_* and resource/estuary_materialization_*: The plan fails when two bindings share a resource, which Estuary would reject at apply.

## 0.1.0 (November 10, 2026)

First release. The provider manages Estuary captures and materializations by running `flowctl`, and needs Terraform 1.11 or later.

FEATURES:

* **New Resource:** `estuary_source_aurora_mysql`
* **New Resource:** `estuary_source_aurora_postgres`
* **New Resource:** `estuary_source_dynamodb`
* **New Resource:** `estuary_source_mongodb`
* **New Resource:** `estuary_source_mysql`
* **New Resource:** `estuary_source_postgres`
* **New Resource:** `estuary_source_rds_mysql`
* **New Resource:** `estuary_source_rds_postgres`
* **New Resource:** `estuary_materialization_aurora_mysql`
* **New Resource:** `estuary_materialization_aurora_postgres`
* **New Resource:** `estuary_materialization_dekaf_bytewax`
* **New Resource:** `estuary_materialization_dekaf_clickhouse`
* **New Resource:** `estuary_materialization_dekaf_generic`
* **New Resource:** `estuary_materialization_dekaf_imply_polaris`
* **New Resource:** `estuary_materialization_dekaf_materialize`
* **New Resource:** `estuary_materialization_dekaf_risingwave`
* **New Resource:** `estuary_materialization_dekaf_singlestore`
* **New Resource:** `estuary_materialization_dekaf_startree`
* **New Resource:** `estuary_materialization_dekaf_tinybird`
* **New Resource:** `estuary_materialization_iceberg`
* **New Resource:** `estuary_materialization_mysql`
* **New Resource:** `estuary_materialization_postgres`
* **New Resource:** `estuary_materialization_rds_mysql`
* **New Resource:** `estuary_materialization_rds_postgres`
* **New Resource:** `estuary_materialization_s3_iceberg`
* **New Resource:** `estuary_materialization_snowflake`
* **New Resource:** `estuary_materialization_webhook`
* **New Data Source:** `estuary_source_aurora_mysql`
* **New Data Source:** `estuary_source_aurora_postgres`
* **New Data Source:** `estuary_source_dynamodb`
* **New Data Source:** `estuary_source_mongodb`
* **New Data Source:** `estuary_source_mysql`
* **New Data Source:** `estuary_source_postgres`
* **New Data Source:** `estuary_source_rds_mysql`
* **New Data Source:** `estuary_source_rds_postgres`
* provider: `tenant`, `token`, `data_plane`, `flowctl_path` and `backend` settings, also read from `ESTUARY_TENANT`, `FLOW_AUTH_TOKEN`, `ESTUARY_DATA_PLANE` and `ESTUARY_BACKEND`.
* resource/estuary_source_* and resource/estuary_materialization_*: Import of existing captures and materializations, backfill triggers per binding and per task, shard settings, and `keep_unmanaged_bindings` to keep or remove the live bindings the configuration doesn't declare.
* Connector secrets are write-only: Terraform sends them to Estuary but never stores them in state or shows them in plans. State keeps a salted hash of each one, so plans warn when a secret changes in the configuration or outside Terraform, and when one is removed.
* Guides: Getting Started, Bindings, Backfills, Secrets, Existing Pipelines, Task Settings and Multiple Environments.
