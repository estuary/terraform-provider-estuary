package graphql

import (
	"context"

	"github.com/estuary/terraform-provider-estuary/internal/catalog"
	commoncatalog "github.com/estuary/terraform-provider-estuary/internal/commons/catalog"
)

// ResourcePaths validates the materialization in a private draft, publishing nothing, and returns the resource path
// Estuary gives each binding, in order. The specs the draft would create are validated on dataPlane.
func (client *Client) ResourcePaths(ctx context.Context, name string, dataPlane string, spec catalog.MaterializationSpec) ([][]string, error) {
	ctx, cancel := client.commandContext(ctx, client.options.ConnectorTimeout)

	defer cancel()

	document, err := client.sealedDocument(ctx, "Validating materialization resource paths", name, spec)

	if err != nil {
		return nil, err
	}

	specs, err := client.processDraft(ctx, name, materializationType, document, func(draftID string) error {
		return client.runPublication(ctx, draftID, dataPlane, true)
	})

	if err != nil {
		return nil, err
	}

	validated, err := draftedDocument(specs, name, materializationType)

	if err != nil {
		return nil, err
	}

	return commoncatalog.ValidatedPaths(validated, name, len(catalog.Bindings(document)))
}
