package materializationpostgres

import (
	"testing"

	"github.com/estuary/terraform-provider-estuary/internal/catalog/materialization/postgres"
	"github.com/estuary/terraform-provider-estuary/internal/resources/resourcetest"
)

func TestPostgresTablesMatchIgnoringCase(test *testing.T) {
	resourcetest.AssertTablesMatchIgnoringCase[postgres.Config, postgres.Resource](test, New, connector, "../../catalog/materialization/postgres/testdata")
	resourcetest.AssertTablesMatchIgnoringCase[postgres.Config, postgres.Resource](test, NewAurora, auroraConnector, "../../catalog/materialization/postgres/testdata")
	resourcetest.AssertTablesMatchIgnoringCase[postgres.Config, postgres.Resource](test, NewRDS, rdsConnector, "../../catalog/materialization/postgres/testdata")
}

func TestPostgresTablesPairIgnoringCase(test *testing.T) {
	resourcetest.AssertTablesPairIgnoringCase[postgres.Config, postgres.Resource](test, New, connector, "../../catalog/materialization/postgres/testdata")
	resourcetest.AssertTablesPairIgnoringCase[postgres.Config, postgres.Resource](test, NewAurora, auroraConnector, "../../catalog/materialization/postgres/testdata")
	resourcetest.AssertTablesPairIgnoringCase[postgres.Config, postgres.Resource](test, NewRDS, rdsConnector, "../../catalog/materialization/postgres/testdata")
}

func TestPostgresSamplesRoundTrip(test *testing.T) {
	resourcetest.AssertMaterializationSamplesRoundTrip[postgres.Config, postgres.Resource](test, connector, "../../catalog/materialization/postgres/testdata")
}
