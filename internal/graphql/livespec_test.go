package graphql

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/estuary/terraform-provider-estuary/internal/estuarytest"
)

func TestReadSpec(test *testing.T) {
	expectations := map[string]struct {
		live      map[string]estuarytest.LiveSpec
		want      map[string]any
		wantError string
	}{
		"missing entry": {},
		"entry being deleted": {
			live: map[string]estuarytest.LiveSpec{"acmeCo/orders": {CatalogType: captureType}},
		},
		"capture": {
			live: map[string]estuarytest.LiveSpec{"acmeCo/orders": {CatalogType: captureType, LastPubID: "0011", Model: json.RawMessage(`{"bindings":[{"backfill":2}],"shards":{"rate":1.5}}`)}},
			want: map[string]any{"bindings": []any{map[string]any{"backfill": 2}}, "shards": map[string]any{"rate": 1.5}, "expectPubId": "0011"},
		},
		"collection": {
			live:      map[string]estuarytest.LiveSpec{"acmeCo/orders": {CatalogType: collectionType, Model: json.RawMessage(`{"key":["/id"]}`)}},
			wantError: "acmeCo/orders is a collection",
		},
		"without bindings": {
			live:      map[string]estuarytest.LiveSpec{"acmeCo/orders": {CatalogType: materializationType, Model: json.RawMessage(`{"endpoint":{}}`)}},
			wantError: "has no bindings list",
		},
	}

	for name, expected := range expectations {
		var estuary *estuarytest.Estuary = &estuarytest.Estuary{Live: expected.live}

		spec, err := startClient(test, estuary).ReadSpec(context.Background(), "acmeCo/orders")

		if expected.wantError == "" && err != nil || expected.wantError != "" && (err == nil || !strings.Contains(err.Error(), expected.wantError)) {
			test.Errorf("%s: error = %v, want %q", name, err, expected.wantError)
		}

		if !reflect.DeepEqual(spec, expected.want) {
			test.Errorf("%s: spec = %#v, want %#v", name, spec, expected.want)
		}
	}
}

func TestReadDataPlane(test *testing.T) {
	var estuary *estuarytest.Estuary = &estuarytest.Estuary{Live: map[string]estuarytest.LiveSpec{"acmeCo/orders": {CatalogType: captureType, DataPlaneName: estuarytest.DataPlane, Model: json.RawMessage(`{"bindings":[]}`)}}}
	var client *Client = startClient(test, estuary)

	for name, want := range map[string]string{"acmeCo/orders": estuarytest.DataPlane, "acmeCo/missing": ""} {
		if dataPlane, err := client.ReadDataPlane(context.Background(), name); err != nil || dataPlane != want {
			test.Errorf("%s: data plane = %q, %v, want %q", name, dataPlane, err, want)
		}
	}
}

func TestEntriesBeingDeletedAreMissing(test *testing.T) {
	var estuary *estuarytest.Estuary = &estuarytest.Estuary{Live: map[string]estuarytest.LiveSpec{
		"acmeCo/source": {CatalogType: captureType, LastPubID: "0011", DataPlaneName: estuarytest.DataPlane},
		"acmeCo/orders": {CatalogType: collectionType, LastPubID: "0011"},
		"acmeCo/users":  {CatalogType: collectionType, LastPubID: "0011", Model: json.RawMessage(`{"key":["/id"]}`)},
	}}
	var client *Client = startClient(test, estuary)

	if missing, err := client.missingCollections(context.Background(), []string{"acmeCo/orders", "acmeCo/users"}); err != nil || !slices.Equal(missing, []string{"acmeCo/orders"}) {
		test.Errorf("missing collections = %v, %v, want acmeCo/orders", missing, err)
	}

	if dataPlane, err := client.ReadDataPlane(context.Background(), "acmeCo/source"); err != nil || dataPlane != "" {
		test.Errorf("data plane = %q, %v, want none", dataPlane, err)
	}

	if err := client.DeleteCatalogEntry(context.Background(), "acmeCo/source"); err == nil || !strings.Contains(err.Error(), "doesn't exist") {
		test.Errorf("error = %v, want the entry missing", err)
	}
}
