package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/estuary/terraform-provider-estuary/internal/catalog"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/capture/mongodb"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/capture/postgres"
	"gopkg.in/yaml.v3"
)

func TestRegisteredConnectorSnapshots(test *testing.T) {
	test.Chdir("../..")

	entries, err := targets(test.Context())
	if err != nil {
		test.Fatal(err)
	}

	files := make(map[string]string)
	for _, entry := range entries {
		files[entry.image] = entry.file
		content, err := os.ReadFile(entry.file)
		if err != nil {
			test.Errorf("%s: %v (run go run ./tools/checkschemas -update)", entry.image, err)
			continue
		}

		var schema catalog.ConnectorSchema
		if err := json.Unmarshal(content, &schema); err != nil || len(schema.Endpoint) == 0 || len(schema.Resource) == 0 {
			test.Errorf("%s: expected endpoint and resource schemas in %s", entry.image, entry.file)
		}
	}

	if files[mongodb.Image] == "" || files[mongodb.ImageAmazonDocumentDB] == "" || files[mongodb.Image] == files[mongodb.ImageAmazonDocumentDB] {
		test.Error("MongoDB and DocumentDB need separate snapshots")
	}
	if files[postgres.ImagePostgres] == "" || files[postgres.ImagePostgres] != files[postgres.ImageAmazonAurora] || files[postgres.ImagePostgres] != files[postgres.ImageAmazonRDS] {
		test.Error("PostgreSQL variants should share one snapshot")
	}
}

func TestImageSchema(test *testing.T) {
	dir := test.TempDir()
	const fakeFlowctl = `#!/bin/sh
set -eu
[ "$#" -eq 4 ] && [ "$1 $2 $3" = "raw spec --source" ] || exit 1
cp "$4" "$SOURCE"
echo '{"configSchema":{"title":"endpoint"},"resourceConfigSchema":{"title":"resource"}}'
`
	if err := os.WriteFile(filepath.Join(dir, "flowctl"), []byte(fakeFlowctl), 0o700); err != nil {
		test.Fatal(err)
	}
	test.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	source := filepath.Join(dir, "source.yaml")
	test.Setenv("SOURCE", source)

	for _, entry := range []target{
		{image: "ghcr.io/estuary/source-postgres:v3", protocol: "capture"},
		{image: "ghcr.io/estuary/materialize-webhook:v1", protocol: "materialization"},
	} {
		schema, err := imageSchema(test.Context(), dir, entry)
		if err != nil || schema.Endpoint["title"] != "endpoint" || schema.Resource["title"] != "resource" {
			test.Fatalf("%s: got schema %v, error %v", entry.image, schema, err)
		}
		content, err := os.ReadFile(source)
		if err != nil {
			test.Fatal(err)
		}

		var spec map[string]any
		if err := yaml.Unmarshal(content, &spec); err != nil {
			test.Fatal(err)
		}
		want := map[string]any{entry.protocol + "s": map[string]any{
			"acmeCo/check": map[string]any{
				"endpoint": map[string]any{"connector": map[string]any{"image": entry.image, "config": map[string]any{}}},
				"bindings": []any{},
			},
		}}
		if !reflect.DeepEqual(spec, want) {
			test.Errorf("flowctl source = %v, want %v", spec, want)
		}
	}
}

func TestDecodeRejectsIncompleteSpec(test *testing.T) {
	for _, input := range []string{
		"{", "null", "{}",
		`{"configSchema":{"type":"object"}}`,
		`{"configSchema":{},"resourceConfigSchema":{"type":"object"}}`,
		`{"configSchema":{"type":"object"},"resourceConfigSchema":"wrong type"}`,
	} {
		if _, err := decode([]byte(input)); err == nil {
			test.Errorf("accepted invalid spec %s", input)
		}
	}
}

func TestCollect(test *testing.T) {
	entries := []target{
		{"example/source-a:v1", "capture", "shared.json"},
		{"example/source-b:v1", "capture", "shared.json"},
	}
	schema := catalog.ConnectorSchema{Endpoint: map[string]any{"type": "object"}, Resource: map[string]any{"type": "object"}}

	schemas, err := collect(entries, func(target) (catalog.ConnectorSchema, error) {
		return schema, nil
	})
	if err != nil || len(schemas) != 1 || len(schemas["shared.json"].images) != 2 {
		test.Fatalf("shared snapshots = %v, err = %v", schemas, err)
	}

	schemas, err = collect(entries, func(entry target) (catalog.ConnectorSchema, error) {
		return catalog.ConnectorSchema{Endpoint: map[string]any{"title": entry.image}, Resource: schema.Resource}, nil
	})
	if schemas != nil || !errors.Is(err, errDrift) || !strings.Contains(err.Error(), "shared.json") || !strings.Contains(err.Error(), "~ endpoint/title") {
		test.Errorf("expected a conflict between variants, got %v, %v", schemas, err)
	}

	schemas, err = collect(entries, func(target) (catalog.ConnectorSchema, error) {
		return catalog.ConnectorSchema{}, errors.New("image pull failed")
	})
	if schemas != nil || err == nil || errors.Is(err, errDrift) || !strings.Contains(err.Error(), entries[0].image) || !strings.Contains(err.Error(), entries[1].image) {
		test.Errorf("expected both failed images, got %v, %v", schemas, err)
	}
}

func TestCompare(test *testing.T) {
	file := filepath.Join(test.TempDir(), "schema.json")
	const before = `{"resource":{"type":"object","properties":{"old":{}}},"endpoint":{"oneOf":[{"secret":false}]}}`
	if err := os.WriteFile(file, []byte(before), 0o600); err != nil {
		test.Fatal(err)
	}

	var schema catalog.ConnectorSchema
	if err := json.Unmarshal([]byte(`{"endpoint":{"oneOf":[{"secret":true}]},"resource":{"properties":{"new":{}},"type":"object"}}`), &schema); err != nil {
		test.Fatal(err)
	}
	schemas := map[string]snapshot{file: {[]string{"example/source:v1"}, schema}}
	var out bytes.Buffer
	if err := compare(&out, schemas, false); !errors.Is(err, errDrift) {
		test.Fatalf("expected drift, got %v", err)
	}
	for _, change := range []string{"example/source:v1", "+ resource/properties/new", "- resource/properties/old", "~ endpoint/oneOf/0/secret"} {
		if !strings.Contains(out.String(), change) {
			test.Errorf("missing %q in %s", change, out.String())
		}
	}

	content, err := os.ReadFile(file)
	if err != nil || string(content) != before {
		test.Fatalf("check changed the file: %s, %v", content, err)
	}
	if err := compare(&out, schemas, true); err != nil {
		test.Fatal(err)
	}
	if err := compare(&out, schemas, false); err != nil {
		test.Fatal(err)
	}
	if changes := differences("endpoint", schema.Endpoint, map[string]any{"oneOf": []any{map[string]any{"secret": true}}}); len(changes) != 0 {
		test.Errorf("unexpected differences: %v", changes)
	}
	if changes := differences("enum", []any{"one"}, []any{"one", "two"}); !reflect.DeepEqual(changes, []string{"~ enum"}) {
		test.Errorf("enum differences = %v", changes)
	}
}

func TestInvalidSnapshotIsNotDrift(test *testing.T) {
	file := filepath.Join(test.TempDir(), "schema.json")
	if err := os.WriteFile(file, []byte("{"), 0o600); err != nil {
		test.Fatal(err)
	}
	var out bytes.Buffer
	if err := compare(&out, map[string]snapshot{file: {}}, false); err == nil || errors.Is(err, errDrift) {
		test.Fatalf("expected a decoding error, got %v", err)
	}
}
