package materializationbigquery

import (
	"github.com/estuary/terraform-provider-estuary/internal/catalog/materialization/bigquery"
	"github.com/estuary/terraform-provider-estuary/internal/resources/builder"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

var connector builder.Connector = builder.Connector{
	TypeName:            "materialization_bigquery",
	Image:               bigquery.Image,
	ConnectorName:       bigquery.ConnectorName,
	Description:         "Materializes Estuary collections into BigQuery tables.",
	CaseSensitiveTables: true,
}

// New returns the estuary_materialization_bigquery resource.
var New func() resource.Resource = builder.NewMaterialization[bigquery.Config, bigquery.Resource](connector)
