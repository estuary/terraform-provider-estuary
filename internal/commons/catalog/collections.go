package catalog

import (
	"fmt"
	"slices"
	"strings"
)

// Collections holds the collections a discovery defines. Copy defines target as previous, without its publication ID.
type Collections interface {
	Defined(name string) bool
	Names() []string
	Copy(previous string, target string)
	Remove(name string)
}

// PublishableCollections returns the collections a capture publishes: the missing ones and, with allBindings, the ones
// discovery defines. A declared binding that renames one to a live collection leaves the live one as it is.
func PublishableCollections(discovered Collections, missing []string, allBindings bool) []string {
	if !allBindings {
		return missing
	}

	return slices.Concat(missing, discovered.Names())
}

// KeepCollections removes every collection but names.
func KeepCollections(collections Collections, names []string) {
	for _, collection := range collections.Names() {
		if !slices.Contains(names, collection) {
			collections.Remove(collection)
		}
	}
}

// RequireCollections fails on the collections of names discovery doesn't define.
func RequireCollections(collections Collections, names []string) error {
	if undefined := UndefinedCollections(names, collections.Defined); len(undefined) > 0 {
		return fmt.Errorf("discovery found no resource for the bindings targeting %s, which Estuary doesn't have yet. "+
			"Check that their resources exist and that the capture's user can read them", strings.Join(undefined, ", "))
	}

	return nil
}

// UndefinedCollections returns the names that aren't defined, in order.
func UndefinedCollections(names []string, defined func(name string) bool) []string {
	var undefined []string

	for _, name := range names {
		if !defined(name) {
			undefined = append(undefined, name)
		}
	}

	return undefined
}
