package sourcemysql

import (
	"testing"

	"github.com/estuary/terraform-provider-estuary/internal/catalog/capture/mysql"
	"github.com/estuary/terraform-provider-estuary/internal/resources/resourcetest"
)

func TestMySQLSamplesRoundTrip(test *testing.T) {
	resourcetest.AssertCaptureSamplesRoundTrip[mysql.Config, mysql.Resource](test, self, "../../catalog/capture/mysql/testdata")
}
