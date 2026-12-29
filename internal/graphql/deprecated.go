package graphql

import (
	"github.com/estuary/terraform-provider-estuary/internal/catalog"
	"github.com/estuary/terraform-provider-estuary/internal/utils"
)

// Materialization fields stored specs may hold under a deprecated name, or omit for their default.
const (
	fieldsKey            string = "fields"
	recommendedKey       string = "recommended"
	requireKey           string = "require"
	deprecatedRequireKey string = "include"
	deprecatedSourceKey  string = "sourceCapture"
)

func renameKey(document map[string]any, deprecated string, current string) {
	if value, found := document[deprecated]; found {
		delete(document, deprecated)

		document[current] = value
	}
}

// updateDeprecated gives the fields of a stored materialization their current names and binding fields their default,
// as flowctl does when it pulls one.
func updateDeprecated(spec map[string]any) {
	renameKey(spec, deprecatedSourceKey, catalog.SourceKey)

	for _, item := range catalog.Bindings(spec) {
		binding, isObject := item.(map[string]any)

		if !isObject {
			continue
		}

		if _, found := binding[fieldsKey]; !found {
			binding[fieldsKey] = map[string]any{recommendedKey: true}
		}

		renameKey(utils.Lookup(binding, fieldsKey), deprecatedRequireKey, requireKey)
	}
}
