package graphql_test

import (
	"context"
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"testing"

	"github.com/estuary/terraform-provider-estuary/internal/catalog"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/capture/postgres"
	"github.com/estuary/terraform-provider-estuary/internal/estuarytest"
	"github.com/estuary/terraform-provider-estuary/internal/flowctl"
	"github.com/estuary/terraform-provider-estuary/internal/graphql"
)

// publishedCatalog is what a backend publishes and reads back.
type publishedCatalog struct {
	Capture         map[string]any
	Materialization map[string]any
	Missing         map[string]any
	DataPlane       string
	Discovered      map[string]map[string]any
	ResourcePaths   [][]string
	StoredCapture   map[string]any
	Republished     map[string]any
	Conflict        bool
	Remaining       []string
}

// parityCapture is a capture with integer, decimal and nested settings, whose types backends must agree on.
func parityCapture() catalog.RawCapture {
	return catalog.RawCapture{
		"autoDiscover": map[string]any{"addNewBindings": false, "evolveIncompatibleCollections": true},
		"endpoint": map[string]any{"connector": map[string]any{
			"image":  "ghcr.io/estuary/source-postgres:v3",
			"config": map[string]any{"address": "123.4.567.89:5432", "credentials": map[string]any{"password": "hunter2"}, "advanced": map[string]any{"backfill_chunk_size": 50000, "ratio": 0.5}},
		}},
		"bindings": []any{map[string]any{"resource": map[string]any{"namespace": "public", "stream": "orders", "priority": 2}, "target": "acmeCo/shop/public/orders", "backfill": 1}},
	}
}

func parityMaterialization() catalog.RawMaterialization {
	return catalog.RawMaterialization{
		"endpoint": map[string]any{"connector": map[string]any{
			"image":  "ghcr.io/estuary/materialize-postgres:v4",
			"config": map[string]any{"address": "123.4.567.90:5432", "credentials": map[string]any{"password": "hunter2"}},
		}},
		"bindings": []any{map[string]any{"resource": map[string]any{"schema": "sales", "table": "orders"}, "source": "acmeCo/shop/public/orders", "fields": map[string]any{"recommended": 1}}},
	}
}

// startBackend returns the backend backendName of the Estuary at serverURL.
func startBackend(test *testing.T, backendName string, serverURL string) catalog.Backend {
	test.Helper()

	if backendName == flowctlBackend {
		return flowctl.NewClient(installProgram(test, "flowctl", flowctlRole, serverURL), estuarytest.Token)
	}

	client, err := graphql.NewClient(graphql.FakeOptions(serverURL))

	if err != nil {
		test.Fatal(err)
	}

	return client
}

// exercise runs every operation of backend over an empty estuary.
func exercise(test *testing.T, estuary *estuarytest.Estuary, backend catalog.Backend) publishedCatalog {
	test.Helper()

	var ctx context.Context = context.Background()
	var result publishedCatalog
	var discovery *catalog.Discovery = &catalog.Discovery{Identifier: postgres.Spec{}, Collections: []string{"acmeCo/shop/public/orders"}}
	var created catalog.RawMaterialization = parityMaterialization()

	succeed := func(err error) {
		test.Helper()

		if err != nil {
			test.Fatal(err)
		}
	}

	succeed(backend.PublishCapture(ctx, captureName, estuarytest.DataPlane, parityCapture(), nil, discovery))

	created[catalog.ExpectPubIDKey] = catalog.NewEntryPubID

	succeed(backend.PublishMaterialization(ctx, materializationName, estuarytest.DataPlane, created))

	discovered, err := backend.DiscoverCapture(ctx, captureName, estuarytest.DataPlane, catalog.RawCapture{"endpoint": parityCapture()["endpoint"], "bindings": []any{}})

	succeed(err)

	result.Discovered = discovered
	result.ResourcePaths, err = backend.ResourcePaths(ctx, materializationName, estuarytest.DataPlane, parityMaterialization())

	succeed(err)

	result.Conflict = backend.PublishMaterialization(ctx, materializationName, "", catalog.RawMaterialization{"bindings": []any{}, catalog.ExpectPubIDKey: catalog.NewEntryPubID}) != nil
	result.Capture, err = backend.ReadSpec(ctx, captureName)

	succeed(err)

	result.Materialization, err = backend.ReadSpec(ctx, materializationName)

	succeed(err)

	result.Missing, err = backend.ReadSpec(ctx, "acmeCo/missing")

	succeed(err)

	result.DataPlane, err = backend.ReadDataPlane(ctx, captureName)

	succeed(err)

	result.StoredCapture = estuary.Model(captureName)

	catalog.Bindings(result.Capture)[0].(map[string]any)[catalog.BackfillKey] = 2

	succeed(backend.PublishCapture(ctx, captureName, "", catalog.RawCapture(result.Capture), []string{"acmeCo/shop/public/orders"}, nil))

	result.Republished = estuary.Model(captureName)

	succeed(backend.DeleteCatalogEntry(ctx, materializationName))

	result.Remaining = estuary.LiveTasks()

	return result
}

func TestBackendsAgree(test *testing.T) {
	var results map[string]publishedCatalog = map[string]publishedCatalog{}

	for _, backendName := range []string{flowctlBackend, graphqlBackend} {
		var estuary *estuarytest.Estuary = &estuarytest.Estuary{}
		var backend catalog.Backend = startBackend(test, backendName, estuary.Serve(test))

		estuary.Finds(captureName, "public", map[string]string{"orders": "acmeCo/shop/public/orders"})

		results[backendName] = exercise(test, estuary, backend)
	}

	var got, want reflect.Value = reflect.ValueOf(results[graphqlBackend]), reflect.ValueOf(results[flowctlBackend])

	for index := range want.NumField() {
		if !reflect.DeepEqual(got.Field(index).Interface(), want.Field(index).Interface()) {
			test.Errorf("%s on GraphQL = %v\nwant as on flowctl %v", want.Type().Field(index).Name, got.Field(index), want.Field(index))
		}
	}

	if result := results[flowctlBackend]; !result.Conflict || result.DataPlane != estuarytest.DataPlane || len(result.Discovered) != 1 || len(result.Remaining) != 1 {
		test.Errorf("flowctl result = %+v, want a conflict, the data plane, a discovered binding and only the capture left", result)
	}
}

func TestCreatedCapturesKeepLiveCollections(test *testing.T) {
	const target string = "acmeCo/billing/orders"
	const discoveredModel string = `{"key":["/id"],"schema":{"type":"object"}}`
	const liveModel string = `{"key":["/id"],"projections":{"total":"/total"},"schema":{"type":"object"}}`

	expectations := map[string]struct {
		live        map[string]estuarytest.LiveSpec
		allBindings bool
		target      string
		users       string
	}{
		"live target":                       {live: map[string]estuarytest.LiveSpec{target: {CatalogType: "collection", LastPubID: "00aa", Model: json.RawMessage(liveModel)}}, target: liveModel},
		"live target with every binding":    {live: map[string]estuarytest.LiveSpec{target: {CatalogType: "collection", LastPubID: "00aa", Model: json.RawMessage(liveModel)}}, allBindings: true, target: liveModel, users: discoveredModel},
		"missing target":                    {target: discoveredModel},
		"missing target with every binding": {allBindings: true, target: discoveredModel, users: discoveredModel},
	}

	for name, expected := range expectations {
		test.Run(name, func(test *testing.T) {
			var estuary *estuarytest.Estuary = &estuarytest.Estuary{Live: maps.Clone(expected.live)}
			var backend catalog.Backend = startBackend(test, graphqlBackend, estuary.Serve(test))
			var created catalog.RawCapture = parityCapture()
			var bound []string

			estuary.Finds(captureName, "public", map[string]string{"orders": "acmeCo/shop/public/orders", "users": "acmeCo/shop/public/users"})

			created[catalog.ExpectPubIDKey] = catalog.NewEntryPubID
			catalog.Bindings(created)[0].(map[string]any)[catalog.TargetKey] = target

			if err := backend.PublishCapture(context.Background(), captureName, estuarytest.DataPlane, created, nil, &catalog.Discovery{Identifier: postgres.Spec{}, Collections: []string{target}, AllBindings: expected.allBindings}); err != nil {
				test.Fatal(err)
			}

			for collection, want := range map[string]string{target: expected.target, "acmeCo/shop/public/users": expected.users, "acmeCo/shop/public/orders": ""} {
				if got := string(estuary.Live[collection].Model); got != want {
					test.Errorf("%s = %s, want %s", collection, got, want)
				}
			}

			for _, binding := range catalog.Bindings(estuary.Model(captureName)) {
				bound = append(bound, catalog.BindingCollection(binding))
			}

			if !slices.Contains(bound, target) || slices.Contains(bound, "acmeCo/shop/public/users") != expected.allBindings {
				test.Errorf("bound collections = %v, want %s, and the undeclared one only with every binding", bound, target)
			}
		})
	}
}
