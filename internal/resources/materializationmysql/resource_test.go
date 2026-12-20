package materializationmysql

import (
	"testing"

	"github.com/estuary/terraform-provider-estuary/internal/catalog/materialization/mysql"
	"github.com/estuary/terraform-provider-estuary/internal/resources/resourcetest"
)

func TestMySQLTablesMatchIgnoringCase(test *testing.T) {
	resourcetest.AssertTablesMatchIgnoringCase[mysql.Config, mysql.Resource](test, New, connector, "../../catalog/materialization/mysql/testdata")
	resourcetest.AssertTablesMatchIgnoringCase[mysql.Config, mysql.Resource](test, NewAurora, auroraConnector, "../../catalog/materialization/mysql/testdata")
	resourcetest.AssertTablesMatchIgnoringCase[mysql.Config, mysql.Resource](test, NewRDS, rdsConnector, "../../catalog/materialization/mysql/testdata")
}

func TestMySQLTablesPairIgnoringCase(test *testing.T) {
	resourcetest.AssertTablesPairIgnoringCase[mysql.Config, mysql.Resource](test, New, connector, "../../catalog/materialization/mysql/testdata")
	resourcetest.AssertTablesPairIgnoringCase[mysql.Config, mysql.Resource](test, NewAurora, auroraConnector, "../../catalog/materialization/mysql/testdata")
	resourcetest.AssertTablesPairIgnoringCase[mysql.Config, mysql.Resource](test, NewRDS, rdsConnector, "../../catalog/materialization/mysql/testdata")
}

func TestMySQLSamplesRoundTrip(test *testing.T) {
	resourcetest.AssertMaterializationSamplesRoundTrip[mysql.Config, mysql.Resource](test, connector, "../../catalog/materialization/mysql/testdata")
}
