package materializationsnowflake

import (
	"testing"

	"github.com/estuary/terraform-provider-estuary/internal/catalog/materialization/snowflake"
	"github.com/estuary/terraform-provider-estuary/internal/resources/resourcetest"
)

func TestSnowflakeTablesMatchIgnoringCase(test *testing.T) {
	resourcetest.AssertTablesMatchIgnoringCase[snowflake.Config, snowflake.Resource](test, New, connector, "../../catalog/materialization/snowflake/testdata")
}

func TestSnowflakeTablesPairIgnoringCase(test *testing.T) {
	resourcetest.AssertTablesPairIgnoringCase[snowflake.Config, snowflake.Resource](test, New, connector, "../../catalog/materialization/snowflake/testdata")
}
