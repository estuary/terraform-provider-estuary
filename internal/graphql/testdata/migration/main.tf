terraform {
  required_providers {
    estuary = {
      source = "estuary/estuary"
    }
  }
}

variable "flowctl_path" {
  type = string
}

variable "token" {
  type      = string
  sensitive = true
}

variable "password" {
  type      = string
  sensitive = true
}

variable "data_plane" {
  type = string
}

variable "tables" {
  type = list(string)
}

provider "estuary" {
  tenant       = "acmeCo/"
  token        = var.token
  flowctl_path = var.flowctl_path
  data_plane   = var.data_plane
}

resource "estuary_source_postgres" "shop" {
  name                    = "shop"
  keep_unmanaged_bindings = true

  auto_discover = {
    evolve_incompatible_collections = true
  }

  config = {
    address      = "123.4.567.89:5432"
    user         = "flow_capture"
    database     = "shop"
    history_mode = false

    credentials = {
      auth_type = "UserPassword"
      password  = var.password
    }
  }

  bindings = [
    for table in var.tables : {
      resource = {
        namespace = "public"
        stream    = table
      }
      target = "acmeCo/shop/public/${table}"
    }
  ]
}

resource "estuary_materialization_postgres" "analytics" {
  name                    = "analytics"
  keep_unmanaged_bindings = true

  source = {
    capture = estuary_source_postgres.shop.catalog_name
  }

  config = {
    address  = "123.4.567.90:5432"
    user     = "flow_materialize"
    database = "analytics"
    schema   = "estuary"

    credentials = {
      auth_type = "UserPassword"
      password  = var.password
    }
  }

  bindings = concat(
    [
      {
        source   = "acmeCo/shop/public/events"
        resource = { table = "events" }
        fields   = null
      },
    ],
    [
      for table in var.tables : {
        source   = "acmeCo/shop/public/${table}"
        resource = { table = table }
        fields = {
          recommended = "1"
          require     = ["id"]
        }
      }
    ],
  )
}

resource "estuary_materialization_dekaf_tinybird" "events" {
  name       = "events"
  depends_on = [estuary_source_postgres.shop]

  config = {
    token              = var.password
    strict_topic_names = false
    deletions          = "cdc"
  }

  bindings = [
    for table in var.tables : {
      source   = "acmeCo/shop/public/${table}"
      resource = { topic_name = table }
    }
  ]
}
