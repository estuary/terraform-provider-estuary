variable "clickhouse_password" {
  type      = string
  sensitive = true
}

# ClickHouse Cloud with a business-hours sync schedule, a table partitioned by month and a delta updates table.
resource "estuary_materialization_clickhouse" "analytics" {
  name = "analytics"

  config = {
    address  = "123456789.us-east-1.aws.clickhouse.cloud:9440"
    database = "analytics"

    credentials = {
      auth_type = "user_password"
      username  = "flow_materialize"
      password  = var.clickhouse_password
    }

    sync_schedule = {
      sync_frequency         = "5m"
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
        table        = "orders"
        partition_by = "toYYYYMM(flow_published_at)"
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

# Following a capture into a self-hosted server with a self-signed certificate, with hard deletes.
resource "estuary_materialization_clickhouse" "raw" {
  name = "raw"

  source = {
    capture            = "acmeCo/aurora/source-amazon-aurora-postgres"
    fields_recommended = "1"
  }

  target_naming = {
    strategy = "prefixTableNames"
  }

  config = {
    address     = "123.4.567.89:9440"
    database    = "raw"
    hard_delete = true

    credentials = {
      auth_type = "user_password"
      username  = "flow_materialize"
      password  = var.clickhouse_password
    }

    advanced = {
      sslmode = "require"
    }
  }

  bindings = [
    {
      source   = "acmeCo/aurora/public/orders"
      resource = { table = "orders" }
    },
  ]
}
