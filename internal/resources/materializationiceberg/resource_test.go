package materializationiceberg

import (
	"testing"

	"github.com/estuary/terraform-provider-estuary/internal/catalog/materialization/iceberg"
	"github.com/estuary/terraform-provider-estuary/internal/resources/resourcetest"
)

func TestIcebergTablesMatchIgnoringCase(test *testing.T) {
	resourcetest.AssertTablesMatchIgnoringCase[iceberg.Config, iceberg.Resource](test, New, connector, "../../catalog/materialization/iceberg/testdata")
}

func TestIcebergTablesPairIgnoringCase(test *testing.T) {
	resourcetest.AssertTablesPairIgnoringCase[iceberg.Config, iceberg.Resource](test, New, connector, "../../catalog/materialization/iceberg/testdata")
}
