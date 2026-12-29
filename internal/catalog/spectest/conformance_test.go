package spectest

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"
)

func TestSchemaTypes(test *testing.T) {
	type config struct {
		Names    []string          `yaml:"names"`
		Settings map[string]string `yaml:"settings"`
		Enabled  *bool             `yaml:"enabled,omitempty"`
		Key      string            `yaml:"key" secret:"true"`
	}

	var schema map[string]any
	if err := json.Unmarshal([]byte(`{
		"$defs":{"flag":{"type":"boolean"}},
		"properties":{
			"names":{"type":["array","null"],"items":{"type":"string"}},
			"settings":{"type":"object","additionalProperties":{"type":"string"}},
			"enabled":{"anyOf":[{"$ref":"#/$defs/flag"},{"type":"null"}]},
			"key":{"type":"string","airbyte_secret":true}
		}
	}`), &schema); err != nil {
		test.Fatal(err)
	}

	if diff := conformance("", reflect.TypeFor[config](), schema, schema, nil); len(diff) != 0 {
		test.Fatalf("unexpected differences: %v", diff)
	}

	type changed struct {
		Names    []int           `yaml:"names"`
		Settings map[string]bool `yaml:"settings"`
		Enabled  string          `yaml:"enabled"`
		Key      string          `yaml:"key"`
	}
	want := []string{
		"enabled: mapped as string, the schema says boolean",
		"key: secret is false, the schema says true",
		"names: mapped as integer, the schema says string",
		"settings: mapped as boolean, the schema says string",
	}
	if diff := conformance("", reflect.TypeFor[changed](), schema, schema, nil); !slices.Equal(diff, want) {
		test.Errorf("differences = %v, want %v", diff, want)
	}
}
