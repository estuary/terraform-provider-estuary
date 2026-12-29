package catalog

import (
	"fmt"

	"github.com/estuary/terraform-provider-estuary/internal/catalog"
)

// ResourcesByTarget returns the resource of each binding of capture by target collection.
func ResourcesByTarget(capture map[string]any) map[string]map[string]any {
	var resources map[string]map[string]any = map[string]map[string]any{}

	for _, binding := range catalog.Bindings(capture) {
		if target := catalog.BindingCollection(binding); target != "" {
			resources[target] = catalog.BindingResource(binding)
		}
	}

	return resources
}

// ValidatedPaths returns the resource path of each binding of the validated materialization name, in order, failing
// when it doesn't hold count bindings each with a path.
func ValidatedPaths(materialization map[string]any, name string, count int) ([][]string, error) {
	var bindings []any = catalog.Bindings(materialization)
	var paths [][]string

	if len(bindings) != count {
		return nil, fmt.Errorf("the validated draft of %s has %d bindings, not the %d validated", name, len(bindings), count)
	}

	for index, binding := range bindings {
		var path []string = catalog.BindingResourcePath(binding)

		if len(path) == 0 {
			return nil, fmt.Errorf("binding %d of the validated draft of %s has no resource path", index, name)
		}

		paths = append(paths, path)
	}

	return paths, nil
}
