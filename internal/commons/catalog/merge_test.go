package catalog

import (
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/estuary/terraform-provider-estuary/internal/catalog"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/capture/mongodb"
	"github.com/estuary/terraform-provider-estuary/internal/utils"
	"gopkg.in/yaml.v3"
)

// fakeCollections maps each collection to the one it was discovered as.
type fakeCollections map[string]string

func (collections fakeCollections) Defined(name string) bool {
	_, defined := collections[name]

	return defined
}

func (collections fakeCollections) Names() []string {
	return slices.Collect(maps.Keys(collections))
}

func (collections fakeCollections) Copy(previous string, target string) {
	collections[target] = collections[previous]
}

func (collections fakeCollections) Remove(name string) {
	delete(collections, name)
}

func TestMergeBindings(test *testing.T) {
	const shop string = `[
		{"resource":{"_meta":{"path":["shop","users"]},"database":"shop","collection":"users"},"target":"acmeCo/shop/users"},
		{"resource":{"database":"shop","collection":"orders"},"target":"acmeCo/shop/orders"}]`
	const events string = `[
		{"resource":{"_meta":{"path":["orders"]},"path":"/orders"},"target":"acmeCo/events"},
		{"resource":{"_meta":{"path":["refunds"]},"path":"/refunds"},"target":"acmeCo/events"}]`

	expectations := map[string]struct {
		discovered  string
		declared    string
		identifier  catalog.BindingsIdentifier
		allBindings bool
		bindings    string
		collections fakeCollections
		wantError   string
	}{
		"declared only": {
			discovered:  shop,
			declared:    `[{"resource":{"database":"shop","collection":"users"},"target":"acmeCo/users"}]`,
			identifier:  mongodb.Spec{},
			bindings:    `[{"resource":{"_meta":{"path":["shop","users"]},"database":"shop","collection":"users"},"target":"acmeCo/users"}]`,
			collections: fakeCollections{"acmeCo/users": "acmeCo/shop/users"},
		},
		"all bindings": {
			discovered:  shop,
			declared:    `[{"resource":{"database":"shop","collection":"orders"},"target":"acmeCo/orders"},{"resource":{"database":"shop","collection":"new"},"target":"acmeCo/new"}]`,
			identifier:  mongodb.Spec{},
			allBindings: true,
			bindings: `[{"resource":{"_meta":{"path":["shop","users"]},"database":"shop","collection":"users"},"target":"acmeCo/shop/users"},
				{"resource":{"database":"shop","collection":"orders"},"target":"acmeCo/orders"},
				{"resource":{"database":"shop","collection":"new"},"target":"acmeCo/new"}]`,
			collections: fakeCollections{"acmeCo/shop/users": "acmeCo/shop/users", "acmeCo/orders": "acmeCo/shop/orders"},
		},
		"renamed over an undeclared collection": {
			discovered:  shop,
			declared:    `[{"resource":{"database":"shop","collection":"users"},"target":"acmeCo/shop/orders"}]`,
			identifier:  mongodb.Spec{},
			bindings:    `[{"resource":{"_meta":{"path":["shop","users"]},"database":"shop","collection":"users"},"target":"acmeCo/shop/orders"}]`,
			collections: fakeCollections{"acmeCo/shop/orders": "acmeCo/shop/users"},
		},
		"merged in declaration order": {
			discovered:  shop,
			declared:    `[{"resource":{"database":"shop","collection":"orders"},"target":"acmeCo/merged"},{"resource":{"database":"shop","collection":"users"},"target":"acmeCo/merged"}]`,
			identifier:  mongodb.Spec{},
			bindings:    `[{"resource":{"database":"shop","collection":"orders"},"target":"acmeCo/merged"},{"resource":{"_meta":{"path":["shop","users"]},"database":"shop","collection":"users"},"target":"acmeCo/merged"}]`,
			collections: fakeCollections{"acmeCo/merged": "acmeCo/shop/orders"},
		},
		"shared target matched by resource": {
			discovered:  events,
			declared:    `[{"resource":{"path":"/refunds","idFromHeader":"X-Id"},"target":"acmeCo/events"},{"resource":{"path":"/orders"},"target":"acmeCo/orders"}]`,
			allBindings: true,
			bindings: `[{"resource":{"_meta":{"path":["orders"]},"path":"/orders"},"target":"acmeCo/orders"},
				{"resource":{"_meta":{"path":["refunds"]},"path":"/refunds","idFromHeader":"X-Id"},"target":"acmeCo/events"}]`,
			collections: fakeCollections{"acmeCo/events": "acmeCo/events", "acmeCo/orders": "acmeCo/events"},
		},
		"ambiguous": {
			discovered: events,
			declared:   `[{"resource":{"path":"/a"},"target":"acmeCo/events"},{"resource":{"path":"/b"},"target":"acmeCo/events"}]`,
			bindings:   `null`,
			wantError:  "2 declared bindings of acmeCo/events",
		},
	}

	for name, expected := range expectations {
		var documents map[string]any
		var collections fakeCollections = fakeCollections{}

		if err := yaml.Unmarshal([]byte(strings.ReplaceAll(`{"capture":{"bindings":`+expected.discovered+`},"declared":`+expected.declared+`,"want":`+expected.bindings+`}`, "\t", "")), &documents); err != nil {
			test.Fatalf("%s: %v", name, err)
		}

		var capture map[string]any = utils.Lookup(documents, "capture")

		for _, binding := range catalog.Bindings(capture) {
			collections[catalog.BindingCollection(binding)] = catalog.BindingCollection(binding)
		}

		err := MergeBindings(capture, collections, documents["declared"].([]any), expected.identifier, expected.allBindings)

		if expected.wantError != "" {
			if err == nil || !strings.Contains(err.Error(), expected.wantError) {
				test.Errorf("%s: error = %v, want %q", name, err, expected.wantError)
			}

			continue
		}

		if err != nil {
			test.Fatalf("%s: %v", name, err)
		}

		if !reflect.DeepEqual(capture["bindings"], documents["want"]) {
			test.Errorf("%s: bindings = %v, want %v", name, capture["bindings"], documents["want"])
		}

		if !maps.Equal(collections, expected.collections) {
			test.Errorf("%s: collections = %v, want %v", name, collections, expected.collections)
		}
	}
}

func TestPublishableCollections(test *testing.T) {
	expectations := map[string]struct {
		allBindings bool
		want        []string
	}{
		"declared bindings": {allBindings: false, want: []string{"acmeCo/missing"}},
		"all bindings":      {allBindings: true, want: []string{"acmeCo/missing", "acmeCo/users"}},
	}

	for name, expected := range expectations {
		if got := PublishableCollections(fakeCollections{"acmeCo/users": ""}, []string{"acmeCo/missing"}, expected.allBindings); !slices.Equal(got, expected.want) {
			test.Errorf("%s: publishable = %v, want %v", name, got, expected.want)
		}
	}
}

func TestKeepAndRequireCollections(test *testing.T) {
	var collections fakeCollections = fakeCollections{"acmeCo/users": "", "acmeCo/orders": ""}

	KeepCollections(collections, []string{"acmeCo/users", "acmeCo/missing"})

	if !maps.Equal(collections, fakeCollections{"acmeCo/users": ""}) {
		test.Errorf("collections = %v, want only acmeCo/users", collections)
	}

	if err := RequireCollections(collections, []string{"acmeCo/users"}); err != nil {
		test.Error(err)
	}

	if err := RequireCollections(collections, []string{"acmeCo/users", "acmeCo/missing"}); err == nil || !strings.Contains(err.Error(), "targeting acmeCo/missing,") {
		test.Errorf("error = %v, want only acmeCo/missing named", err)
	}
}
