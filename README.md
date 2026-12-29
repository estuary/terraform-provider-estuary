# Estuary Terraform Provider

<p align="center">
  <a href="https://estuary.dev"><img src="https://docs.estuary.dev/img/estuary-new.png" alt="Estuary"></a>
</p>
<p align="center">
    <b>Build millisecond-latency, scalable, future-proof data pipelines in minutes</b>
</p>

<div align="center">

![Go](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white)
![Terraform Plugin Framework](https://img.shields.io/badge/terraform--plugin--framework-v1.19.0-844FBA?logo=terraform&logoColor=white)
![yaml.v3](https://img.shields.io/badge/yaml.v3-v3.0.1-lightgrey)
</div>

We are pleased to present the Estuary Terraform provider, a dedicated provider for managing Estuary objects using Infrastructure as Code (IaC). With it, you can manage your connectors, both captures (sources) and materializations.

Estuary is an ETL data pipeline platform that combines batch and real-time data. With Estuary, you can choose from hundreds of in-house low- and no-code connectors, transform and aggregate data, and power truly real-time applications.

## Documentation

The provider documentation is available on the [Terraform Registry](https://registry.terraform.io/providers/estuary/estuary/latest/docs): There you can find the provider configuration, resources and data source, specifications, also the usage guides guides.

We recommend starting from [Getting Started](https://registry.terraform.io/providers/estuary/estuary/latest/docs/guides/getting-started).

## Quick Start

### Requirements

| Requirement | Minimum Version |
|---|---|
| Terraform | >= 1.11 |
| Go (for local development) | >= 1.27 |
| `flowctl` CLI | Latest, available on `PATH` or set through `flowctl_path` |
| Estuary account | [Sign up for free](https://dashboard.estuary.dev) |

> [!WARNING]
> Currently, `flowctl` is the only backend the provider supports for acting on the Estuary platform, so it must be installed on the host where Terraform runs.

Install `flowctl` by following the [official docs](https://docs.estuary.dev/concepts/flowctl/).

---

### Installation

```hcl
terraform {
  required_version = ">= 1.11"

  required_providers {
    estuary = {
      source  = "estuary/estuary"
      version = "~> 0.1.3"
    }
  }
}
```

Then run:

```bash
terraform init
```

## Connectors

Connectors configured the same way share one page, with examples and every attribute.

### Captures

| Connector | Resources |
|---|---|
| [Amazon DynamoDB](internal/resources/sourcedynamodb/README.md) | `estuary_source_dynamodb` |
| [Apache Kafka](internal/resources/sourcekafka/README.md) | `estuary_source_kafka` |
| [Apple App Store](internal/resources/sourceappleappstore/README.md) | `estuary_source_apple_app_store` |
| [Facebook Marketing](internal/resources/sourcefacebookmarketing/README.md) | `estuary_source_facebook_marketing` |
| [Google Play](internal/resources/sourcegoogleplay/README.md) | `estuary_source_google_play` |
| [Google Search Console](internal/resources/sourcegooglesearchconsole/README.md) | `estuary_source_google_search_console` |
| [HTTP Ingest (Webhook)](internal/resources/sourcehttpingest/README.md) | `estuary_source_http_ingest` |
| [MongoDB and Amazon DocumentDB](internal/resources/sourcemongodb/README.md) | `estuary_source_mongodb`, `estuary_source_amazon_documentdb` |
| [MySQL](internal/resources/sourcemysql/README.md) | `estuary_source_mysql`, `estuary_source_aurora_mysql`, `estuary_source_rds_mysql` |
| [MySQL and Amazon Redshift (batch)](internal/resources/sourcesqlbatch/README.md) | `estuary_source_mysql_batch`, `estuary_source_redshift_batch` |
| [PostgreSQL](internal/resources/sourcepostgres/README.md) | `estuary_source_postgres`, `estuary_source_aurora_postgres`, `estuary_source_rds_postgres` |
| [Salesforce](internal/resources/sourcesalesforce/README.md) | `estuary_source_salesforce` |
| [Stripe](internal/resources/sourcestripe/README.md) | `estuary_source_stripe` |
| [Zendesk Support](internal/resources/sourcezendesksupport/README.md) | `estuary_source_zendesk_support` |

### Materializations

| Connector | Resources |
|---|---|
| [Apache Iceberg](internal/resources/materializationiceberg/README.md) | `estuary_materialization_iceberg` |
| [Apache Iceberg Tables in Amazon S3 (delta updates)](internal/resources/materializations3iceberg/README.md) | `estuary_materialization_s3_iceberg` |
| [Apache Kafka](internal/resources/materializationkafka/README.md) | `estuary_materialization_kafka` |
| [BigQuery](internal/resources/materializationbigquery/README.md) | `estuary_materialization_bigquery` |
| [ClickHouse](internal/resources/materializationclickhouse/README.md) | `estuary_materialization_clickhouse` |
| [Databricks](internal/resources/materializationdatabricks/README.md) | `estuary_materialization_databricks` |
| [Dekaf](internal/resources/materializationdekaf/README.md) | `estuary_materialization_dekaf_generic`, `estuary_materialization_dekaf_bytewax`, `estuary_materialization_dekaf_clickhouse`, `estuary_materialization_dekaf_imply_polaris`, `estuary_materialization_dekaf_materialize`, `estuary_materialization_dekaf_risingwave`, `estuary_materialization_dekaf_singlestore`, `estuary_materialization_dekaf_startree`, `estuary_materialization_dekaf_tinybird` |
| [HTTP Webhook](internal/resources/materializationwebhook/README.md) | `estuary_materialization_webhook` |
| [MySQL](internal/resources/materializationmysql/README.md) | `estuary_materialization_mysql`, `estuary_materialization_aurora_mysql`, `estuary_materialization_rds_mysql` |
| [PostgreSQL](internal/resources/materializationpostgres/README.md) | `estuary_materialization_postgres`, `estuary_materialization_aurora_postgres`, `estuary_materialization_rds_postgres` |
| [Snowflake](internal/resources/materializationsnowflake/README.md) | `estuary_materialization_snowflake` |

## Development Guide

- [Prerequisites](#prerequisites)
- [Local Setup](#local-setup)
- [Project Structure](#project-structure)
- [Adding a Connector](#adding-a-connector)
- [Testing](#testing)
- [Documentation](#documentation)
- [Submitting Changes](#submitting-changes)
- [Releasing](#releasing)

### Prerequisites

| Tool | Version | Purpose |
|---|---|---|
| [Go](https://go.dev/dl/) | >= 1.27 | Build and test the provider |
| [Terraform](https://developer.hashicorp.com/terraform/install) | >= 1.11 | Run the provider locally |
| [`flowctl`](https://docs.estuary.dev/concepts/flowctl/) | Latest | Backend the provider calls to act on Estuary |

### Local Setup

**1. Clone and build**

```bash
git clone https://github.com/estuary/terraform-provider-estuary.git
cd terraform-provider-estuary
go build -o terraform-provider-estuary .
```

**2. Use the local build**

Add a `dev_overrides` block to `~/.terraformrc`, so Terraform loads your binary instead of the Registry release:

```hcl
provider_installation {
  dev_overrides {
    "estuary/estuary" = "/absolute/path/to/terraform-provider-estuary"
  }
  direct {}
}
```

**3. Run it**

With overrides on, skip `terraform init` and run `terraform plan` or `terraform apply` from any configuration. Rebuild after every code change.

> [!TIP]
> Set `TF_LOG=DEBUG` to see the provider's logs, including the `flowctl` commands it runs.

### Project Structure

```text
internal/
├── catalog/              # Connector specs: Go structs mirroring each connector's catalog YAML
│   ├── capture/          # Source connectors
│   ├── materialization/  # Destination connectors
│   ├── common/           # Shared blocks (auth, endpoint, SSL mode)
│   └── spectest/         # Shared test suites every spec runs
├── flowctl/              # flowctl client: catalog reads, discovery and publication
├── provider/             # Provider configuration and resource registry
└── resources/
    ├── builder/          # Generic resource and data source built from a spec
    ├── resourcetest/     # Shared harness the resource packages test with
    ├── materialization*/ # Destination resources of one connector family, with its README
    └── source*/          # Source resources and data sources of one connector family, with its README
examples/                 # HCL samples rendered into the Registry docs
templates/                # tfplugindocs templates and guides
```

### Adding a Connector

The steps below use the HTTP Webhook materialization as the reference. Captures follow the same steps, with the spec under `internal/catalog/capture/` and the resource in a `source*` package.

A resource package covers a connector family, not one connector: `sourcemysql` holds the MySQL, RDS MySQL and Aurora MySQL resources, all built from the `capture/mysql` spec. Add a variant of an existing family to that package instead of creating a new one.

**1. Define the spec** in `internal/catalog/materialization/webhook/spec.go`. Each field maps to a key of the connector's config, and its tags drive the Terraform schema:

```go
const Image string = "ghcr.io/estuary/materialize-webhook:v1"
const ConnectorName string = "materialize-webhook"

type Config struct {
	Address string   `yaml:"address" credentials:"forbidden" description:"Base URL the requests are sent to."`
	Headers *Headers `yaml:"headers,omitempty" description:"HTTP headers of the requests."`
}
```

| Tag | Effect |
|---|---|
| `yaml` | Key in the connector config; `omitempty` makes the attribute optional |
| `description` | Attribute description in the schema and the Registry docs (required) |
| `secret:"true"` | Write-only attribute, never stored in state. String fields whose key contains `password`, `secret`, `token`, `private`, `credential`, `api_key` or `client_key` are secret without the tag |
| `credentials:"forbidden"` | The plan rejects connection strings with embedded credentials |
| `credentials:"password"` | The plan rejects connection strings with an embedded password, but allows the user |
| `enum:"a,b"` | Restricts the attribute to the comma-separated values |
| `backfill:"mode"` | Marks the binding resource's backfill mode; changing it requires a backfill |
| `x-collection-name:"true"` | Marks the binding resource's target table or topic |
| `x-schema-name:"true"` | Marks the binding resource's target schema |
| `x-delta-updates:"true"` | Marks the binding resource's delta-updates flag (bool fields only) |
| `x-default-namespace:"true"` | Marks the endpoint's default schema for bindings |
| `validate:"input"` | Marks a field the spec struct's `catalog.Validator` reads. The plan skips the rule while the attribute is unknown, and reads other unknown attributes as null. A blank value, empty or only whitespace, of an optional string with the tag is rejected, and a blank live value reads as unset, as the rule reads it. Any value but `input` fails the schema build |

Every tag except `yaml`, `description`, `validate` and `x-delta-updates` applies only to string fields. On other types, building the schema fails, which `go test ./...` catches.

**2. Create the resource** in `internal/resources/materializationwebhook/resource.go`:

```go
var New func() resource.Resource = builder.NewMaterialization[webhook.Config, webhook.Resource](builder.Connector{
	TypeName:      "materialization_webhook",
	Image:         webhook.Image,
	ConnectorName: webhook.ConnectorName,
	Description:   "Sends the documents of Estuary collections to an HTTP endpoint of your server.",
})
```

Captures use `builder.NewCapture`, and also expose a data source through `builder.NewCaptureDataSource`.

Materializations that don't run a connector image, such as Dekaf, use `builder.NewMaterializationFromDocument` instead. They define their own Terraform document type, which maps to and from the catalog spec through `Spec` and `FromSpec` (see `internal/resources/materializationdekaf/resource.go`).

**3. Register it** in `internal/provider/registry.go`, keeping the list sorted by Terraform type name:

```go
var resources []func() resource.Resource = []func() resource.Resource{
	// ...
	materializationwebhook.New,
}
```

**4. Add tests and samples.** Put sample catalog specs under `testdata/` and run the shared suite against them. Fetch the [connector schema snapshot](#connector-schema-drift) and add a `TestSchemaConformance` test. Test the resource in its own package, not in `builder` (see [Testing](#testing)).

**5. Document it.** Add the example, the connector `README.md` and a row in the [Connectors](#connectors) table (see [Documentation](#documentation)).

### Testing

Every spec runs the shared conformance suite, plus its own checks on the samples in `testdata/`:

```go
func TestSpec(test *testing.T) {
	spectest.RunMaterializationSuite[Spec](test, spectest.Connector{Image: Image, Name: ConnectorName})
}

func TestSchemaConformance(test *testing.T) {
	spectest.AssertConformsToSchema[Config, Resource](test)
}
```

A resource's own tests live in its package, as `resource_test.go`. The `resourcetest` package drives the resource as Terraform does, over an in-memory backend holding a live spec: it imports, plans and applies, and checks which attributes are write-only.

```go
func TestStripeImportPlansNoChanges(test *testing.T) {
	entry := resourcetest.NewCapture[stripe.Config, stripe.Resource](test, New, connector, live)

	var state tftypes.Value = entry.ImportState(test, "acmeCo/payments/source-stripe-native", false)

	entry.AssertPlansNoChanges(test, "acmeCo/payments", spec, state)
}
```

Keep connector tests out of `builder`, whose own tests cover the builder itself.

Run the checks before pushing:

```bash
go vet ./...
go test ./...
go tool -modfile=tools/golangci-lint.mod golangci-lint run ./...

# A single package or test
go test ./internal/catalog/materialization/webhook/ -run TestSpec -v
```

`internal/provider/registry_test.go` fails when an attribute is missing a description. It walks every resource attribute, nested ones included, and every data source attribute. Data source schemas are flat (`name` and `live_bindings`), so a top-level check covers them.

#### Connector schema drift

Pull requests check each connector's Go types against `testdata/schema.json` without fetching live schemas. The shared conformance test compares YAML keys, types, secret flags and enums in the endpoint and binding resource. It also checks for required fields that would drop a valid zero value. Document any deliberate exceptions in the connector's test.

To check the snapshots themselves, start Docker and run `go run ./tools/checkschemas` from the repository root. The checker runs `flowctl raw spec` for each public image tag in the provider registry. It needs no Estuary token or registry login. The first run downloads the images and can take several minutes.

The checker reports added, removed and changed JSON paths. It compares all schema fields, including descriptions, and ignores JSON object key order and formatting. Dekaf has no image and uses only its local conformance test.

The [Connector schema drift workflow](.github/workflows/connector-schemas.yaml) checks `main` on Mondays at 09:17 UTC and on manual runs. Confirmed drift fails the workflow and opens one **Connector schema drift** issue. Further drift updates that open issue with the latest image tags, changed paths and run link. Keep notes below the end marker or in comments. Close the issue after verifying the fix. Clean runs and failed image checks leave issues untouched.

Only the reporting job has `issues: write` permission. It uses GitHub's built-in token. No extra secrets are needed, and the workflow never writes snapshots.

To review a change or add a new connector, run these commands from the repository root.

```bash
go run ./tools/checkschemas -update
git status --short internal/catalog
git diff -- internal/catalog
go test ./internal/catalog/... ./tools/checkschemas
```

Inspect new snapshot files too. If variants sharing a snapshot diverge, give the variant its own snapshot and conformance test, as for Amazon DocumentDB. Update the Go mappings, samples, connector README and generated docs together, then rerun the read-only check.

### Documentation

The documentation comes from three places:

| Source | Becomes |
|---|---|
| `internal/resources/<connector>/README.md` | The connector's page on [docs.estuary.dev](https://docs.estuary.dev) |
| Schema descriptions, `examples/` and `templates/` | The Registry pages under `docs/`, generated by [`tfplugindocs`](https://github.com/hashicorp/terraform-plugin-docs) |
| `templates/guides/` | The Registry guides under `docs/guides/` |

Each new resource needs `examples/resources/estuary_<type>/resource.tf`, and each data source `examples/data-sources/estuary_<type>/data-source.tf`. Attribute descriptions live in the spec's `description` tags and in the connector README's tables, so change both together.

Never edit `docs/` by hand. Regenerate it and commit the result with your change, since the Terraform Registry publishes the `docs/` of each release tag:

```bash
go generate ./...
```

A pre-commit hook does this for you: when a commit touches `internal/`, `examples/`, `templates/`, `main.go` or `go.mod`, it regenerates `docs/` and stages the result. Enable it once per clone:

```bash
git config core.hooksPath .githooks
```

### Submitting Changes

1. Branch off `main` as `<your-name>/<type>/<topic>`, such as `jdoe/feat/bigquery-materialization`.
2. Write commit messages as `<type>: <summary>`, where the type is `feat`, `fix` or `chore`.
3. Before opening the pull request, check that:
   - [ ] `go vet ./...` and `go test ./...` pass
   - [ ] `go generate ./...` ran, by hand or through the pre-commit hook, and its `docs/` changes are committed, and new resources have examples and a README
   - [ ] A user-facing change has an entry under `Unreleased` in [CHANGELOG.md](CHANGELOG.md)
4. Open the pull request against `main`.

### Releasing

Releases are cut by pushing a version tag on `main`. Only release maintainers can push `v*` tags.

1. In [CHANGELOG.md](CHANGELOG.md), rename `Unreleased` to the version and date, such as `0.2.0 (January 12, 2027)`, add an empty `Unreleased` above it, and merge that change to `main`.
2. Pick the next [semantic version](https://semver.org), such as `v0.2.0`, and tag the `main` commit to release:

   ```bash
   git switch main
   git pull
   git tag v0.2.0
   git push origin v0.2.0
   ```

3. The push starts the `Release` workflow. Approve its run in the `release` environment, which holds the signing key.
4. The workflow checks that the tag's commit is on `main` and that [CHANGELOG.md](CHANGELOG.md) has one nonempty entry for the version. It uses that entry as the GitHub release notes and links new resources and data sources to their versioned Registry docs. To preview the notes locally, run `go run ./tools/releasenotes v0.2.0`.
5. The workflow builds the provider for every platform, signs the checksums with the Estuary GPG key and publishes a GitHub Release.
6. The Terraform Registry picks up the GitHub Release within a few minutes. Terraform downloads the provider from that release, so never delete one that was published.
