package materializationclickhouse

import (
	"github.com/estuary/terraform-provider-estuary/internal/catalog/materialization/clickhouse"
	"github.com/estuary/terraform-provider-estuary/internal/resources/builder"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

var connector builder.Connector = builder.Connector{
	TypeName:            "materialization_clickhouse",
	Image:               clickhouse.Image,
	ConnectorName:       clickhouse.ConnectorName,
	Description:         "Materializes Estuary collections into ClickHouse tables, writing over the ClickHouse native protocol.",
	CaseSensitiveTables: true,
}

// New returns the estuary_materialization_clickhouse resource.
var New func() resource.Resource = builder.NewMaterialization[clickhouse.Config, clickhouse.Resource](connector)
