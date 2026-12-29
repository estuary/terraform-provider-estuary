package catalog

import (
	"fmt"
	"maps"
	"reflect"
	"slices"

	"github.com/estuary/terraform-provider-estuary/internal/catalog"
)

// collectionRename is a discovered collection a declared binding targets under another name.
type collectionRename struct {
	previous string
	target   string
}

// MergeBindings replaces the discovered bindings of capture with the declared ones of the same resource, keeping their
// metadata and renaming their collections, and drops the others unless allBindings.
func MergeBindings(capture map[string]any, collections Collections, declared []any, identifier catalog.BindingsIdentifier, allBindings bool) error {
	var bindings []any = catalog.Bindings(capture)
	var renames []collectionRename

	positions, err := declaredPositions(bindings, declared, identifier)

	if err != nil {
		return err
	}

	if !allBindings {
		dropCollections(collections, bindings, positions)
	}

	for index, binding := range declared {
		var position int = positions[index]

		if position == -1 {
			bindings = append(bindings, binding)

			continue
		}

		var target string = catalog.BindingCollection(binding)
		var previous string = catalog.BindingCollection(bindings[position])

		catalog.KeepResourceMeta(bindings[position], binding)

		if target != previous {
			renames = append(renames, collectionRename{previous: previous, target: target})
		}

		bindings[position] = binding
	}

	if !allBindings {
		bindings = slices.Clone(declared)
	}

	capture[catalog.BindingsKey] = bindings

	renameCollections(collections, renames, bindings)

	return nil
}

// dropCollections removes the collections targeted only by discovered bindings that no declared one replaces.
func dropCollections(collections Collections, bindings []any, positions []int) {
	var kept []string

	for _, position := range positions {
		if position != -1 {
			kept = append(kept, catalog.BindingCollection(bindings[position]))
		}
	}

	for _, binding := range bindings {
		if collection := catalog.BindingCollection(binding); !slices.Contains(kept, collection) {
			collections.Remove(collection)
		}
	}
}

// renameCollections defines each new target, where undefined, in declaration order, then removes each previous name no
// binding targets.
func renameCollections(collections Collections, renames []collectionRename, bindings []any) {
	for _, rename := range renames {
		if collections.Defined(rename.previous) && !collections.Defined(rename.target) {
			collections.Copy(rename.previous, rename.target)
		}
	}

	for _, rename := range renames {
		if !slices.ContainsFunc(bindings, func(binding any) bool { return catalog.BindingCollection(binding) == rename.previous }) {
			collections.Remove(rename.previous)
		}
	}
}

// declaredPositions returns the discovered binding each declared one replaces, -1 when none: the one of its resource
// path, else the one whose resource it extends, else the only one left of its target.
func declaredPositions(discovered []any, declared []any, identifier catalog.BindingsIdentifier) ([]int, error) {
	var positions []int = make([]int, len(declared))
	var declaredPaths []string = make([]string, len(declared))
	var discoveredPaths []string = make([]string, len(discovered))
	var byPath map[string][]int = map[string][]int{}
	var taken map[int]bool = map[int]bool{}

	for position, binding := range discovered {
		discoveredPaths[position], _ = bindingPath(binding, identifier)

		if discoveredPaths[position] != "" {
			byPath[discoveredPaths[position]] = append(byPath[discoveredPaths[position]], position)
		}
	}

	for index, binding := range declared {
		path, err := bindingPath(binding, identifier)

		if err != nil {
			return nil, err
		}

		declaredPaths[index] = path
		positions[index] = -1

		if queue := byPath[path]; path != "" && len(queue) > 0 {
			positions[index] = queue[0]
			byPath[path] = queue[1:]
			taken[queue[0]] = true
		}
	}

	for index, binding := range declared {
		if declaredPaths[index] != "" {
			continue
		}

		for position, candidate := range discovered {
			if !taken[position] && discoveredPaths[position] == "" && extendsResource(binding, candidate) {
				positions[index] = position
				taken[position] = true

				break
			}
		}
	}

	var waiting map[string][]int = map[string][]int{}
	var left map[string][]int = map[string][]int{}

	for index, binding := range declared {
		if declaredPaths[index] == "" && positions[index] == -1 {
			waiting[catalog.BindingCollection(binding)] = append(waiting[catalog.BindingCollection(binding)], index)
		}
	}

	for position, binding := range discovered {
		if discoveredPaths[position] == "" && !taken[position] {
			left[catalog.BindingCollection(binding)] = append(left[catalog.BindingCollection(binding)], position)
		}
	}

	for _, target := range slices.Sorted(maps.Keys(waiting)) {
		var indexes []int = waiting[target]
		var candidates []int = left[target]

		if len(indexes) == 1 && len(candidates) == 1 {
			positions[indexes[0]] = candidates[0]
		} else if len(candidates) > 0 {
			return nil, fmt.Errorf("%d declared bindings of %s don't extend any of the %d discovered resources left for it, so which "+
				"discovered binding each replaces is ambiguous: declare each with every field of the discovered resource it replaces",
				len(indexes), target, len(candidates))
		}
	}

	return positions, nil
}

// bindingPath returns the resource path key of a binding, empty when the resource has none.
func bindingPath(binding any, identifier catalog.BindingsIdentifier) (string, error) {
	if identifier == nil {
		return "", nil
	}

	return identifier.ResourcePath(catalog.BindingResource(binding))
}

// extendsResource reports whether binding sets every resource field of discovered, metadata aside, to the same value.
func extendsResource(binding any, discovered any) bool {
	var resource map[string]any = catalog.BindingResource(binding)
	var compared int

	for key, value := range catalog.BindingResource(discovered) {
		if key == catalog.ResourceMetaKey {
			continue
		}

		if !reflect.DeepEqual(resource[key], value) {
			return false
		}

		compared++
	}

	return compared > 0
}
