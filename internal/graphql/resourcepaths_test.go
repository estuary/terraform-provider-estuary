package graphql

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/estuary/terraform-provider-estuary/internal/catalog"
	"github.com/estuary/terraform-provider-estuary/internal/estuarytest"
)

func TestResourcePaths(test *testing.T) {
	expectations := map[string]struct {
		validated string
		paths     [][]string
		wantError string
	}{
		"validated":        {`{"bindings":[{"resource":{"_meta":{"path":["public","b"]}}},{"resource":{"_meta":{"path":["public","a"]}}}]}`, [][]string{{"public", "b"}, {"public", "a"}}, ""},
		"missing path":     {`{"bindings":[{"resource":{"_meta":{"path":["public","b"]}}},{"resource":{}}]}`, nil, "binding 1"},
		"missing bindings": {`{"bindings":[]}`, nil, "has 0 bindings, not the 2 validated"},
	}

	for name, expected := range expectations {
		var estuary *estuarytest.Estuary = &estuarytest.Estuary{
			PublicationStatus: []string{"success"},
			Validated:         []estuarytest.DraftSpec{{CatalogName: "acmeCo/materialize", CatalogType: materializationType, Model: json.RawMessage(expected.validated)}},
		}

		paths, err := startClient(test, estuary).ResourcePaths(context.Background(), "acmeCo/materialize", estuarytest.DataPlane, catalog.RawMaterialization{"bindings": []any{map[string]any{}, map[string]any{}}})

		if expected.wantError == "" && err != nil || expected.wantError != "" && (err == nil || !strings.Contains(err.Error(), expected.wantError)) {
			test.Errorf("%s: error = %v, want %q", name, err, expected.wantError)
		}

		if !reflect.DeepEqual(paths, expected.paths) {
			test.Errorf("%s: paths = %v, want %v", name, paths, expected.paths)
		}

		if variables := estuary.Variables["CreatePublication"]; variables["dryRun"] != true || variables["dataPlane"] != estuarytest.DataPlane {
			test.Errorf("%s: publication variables = %v, want a dry run on the data plane", name, variables)
		}

		estuary.AssertOperations(test, "CreateDraft", "StageDraftSpecs", "CreatePublication", "Publication", "DraftSpecs", "DeleteDraft")
	}
}
