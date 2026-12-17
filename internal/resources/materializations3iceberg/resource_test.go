package materializations3iceberg

import (
	"testing"

	"github.com/estuary/terraform-provider-estuary/internal/catalog/materialization/s3iceberg"
	"github.com/estuary/terraform-provider-estuary/internal/resources/resourcetest"
)

func TestS3IcebergTablesMatchIgnoringCase(test *testing.T) {
	resourcetest.AssertTablesMatchIgnoringCase[s3iceberg.Config, s3iceberg.Resource](test, New, connector, "../../catalog/materialization/s3iceberg/testdata")
}

func TestS3IcebergTablesPairIgnoringCase(test *testing.T) {
	resourcetest.AssertTablesPairIgnoringCase[s3iceberg.Config, s3iceberg.Resource](test, New, connector, "../../catalog/materialization/s3iceberg/testdata")
}
