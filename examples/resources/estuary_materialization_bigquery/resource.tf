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

# Follow a capture using Workload Identity Federation.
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
