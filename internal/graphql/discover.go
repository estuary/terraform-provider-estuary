package graphql

import (
	"context"
	"maps"
	"slices"

	"github.com/estuary/terraform-provider-estuary/internal/catalog"
	commoncatalog "github.com/estuary/terraform-provider-estuary/internal/commons/catalog"
)

var discoveryJob jobKind = jobKind{name: "discovery", queued: "QUEUED", success: "SUCCESS"}

// draftCollections are the drafted collections of a discovery by name.
type draftCollections map[string]draftSpec

var _ commoncatalog.Collections = draftCollections(nil)

// discoveredCatalog is a discovered capture and the collections discovery defines for its bindings, by name.
type discoveredCatalog struct {
	capture     map[string]any
	collections draftCollections
}

type createDiscoverData struct {
	CreateDiscover createdJob `json:"createDiscover"`
}

type discoverData struct {
	Discover *struct {
		Status string       `json:"status"`
		Errors []draftError `json:"errors"`
	} `json:"discover"`
}

// Defined reports whether the collection name is drafted.
func (collections draftCollections) Defined(name string) bool {
	_, defined := collections[name]

	return defined
}

// Names returns the name of every drafted collection.
func (collections draftCollections) Names() []string {
	return slices.Collect(maps.Keys(collections))
}

// Copy drafts target as previous, without its expected publication ID.
func (collections draftCollections) Copy(previous string, target string) {
	collections[target] = draftSpec{
		CatalogName: target,
		CatalogType: collections[previous].CatalogType,
		Model:       collections[previous].Model,
	}
}

// Remove removes the collection name from the draft.
func (collections draftCollections) Remove(name string) {
	delete(collections, name)
}

// runDiscover discovers the capture staged in the draft and waits for its results to be merged into the draft.
func (client *Client) runDiscover(ctx context.Context, draftID string, name string, dataPlane string) error {
	created, err := execute[createDiscoverData](ctx, client, createDiscoverOperation, map[string]any{
		draftIDVariable: draftID,
		"captureName":   name,
		"dataPlane":     optional(dataPlane),
	})

	if err != nil {
		return err
	}

	return client.awaitJob(ctx, discoveryJob, func() (*jobState, error) {
		current, err := execute[discoverData](ctx, client, discoverOperation, map[string]any{"id": created.CreateDiscover.ID})

		if err != nil || current.Discover == nil {
			return nil, err
		}

		return &jobState{status: current.Discover.Status, errors: current.Discover.Errors}, nil
	})
}

// discover discovers the sealed capture document in a private draft and returns the merged catalog.
func (client *Client) discover(ctx context.Context, name string, dataPlane string, document map[string]any) (*discoveredCatalog, error) {
	var collections draftCollections = draftCollections{}

	specs, err := client.processDraft(ctx, name, captureType, document, func(draftID string) error {
		return client.runDiscover(ctx, draftID, name, dataPlane)
	})

	if err != nil {
		return nil, err
	}

	capture, err := draftedDocument(specs, name, captureType)

	if err != nil {
		return nil, err
	}

	for _, spec := range specs {
		if spec.isType(collectionType) {
			collections[spec.CatalogName] = spec
		}
	}

	return &discoveredCatalog{capture: capture, collections: collections}, nil
}

// discoverDeclared discovers the capture without its declared bindings, whose collections may not exist yet, and lays
// them over the discovered ones, failing on missing collections discovery doesn't define.
func (client *Client) discoverDeclared(ctx context.Context, name string, dataPlane string, document map[string]any, discovery catalog.Discovery, missing []string) (*discoveredCatalog, error) {
	var unbound map[string]any = maps.Clone(document)

	unbound[catalog.BindingsKey] = []any{}

	discovered, err := client.discover(ctx, name, dataPlane, unbound)

	if err != nil {
		return nil, err
	}

	for _, key := range []string{catalog.EndpointKey, catalog.ExpectPubIDKey} {
		if value, found := document[key]; found {
			discovered.capture[key] = value
		}
	}

	var publishable []string = commoncatalog.PublishableCollections(discovered.collections, missing, discovery.AllBindings)

	if err := commoncatalog.MergeBindings(discovered.capture, discovered.collections, catalog.Bindings(document), discovery.Identifier, discovery.AllBindings); err != nil {
		return nil, err
	}

	commoncatalog.KeepCollections(discovered.collections, publishable)

	return discovered, commoncatalog.RequireCollections(discovered.collections, missing)
}

// completeCapture returns the capture document with the collections to create along with it, which it discovers only
// when Estuary misses some or discovery takes every binding.
func (client *Client) completeCapture(ctx context.Context, name string, dataPlane string, document map[string]any, discovery *catalog.Discovery) (*discoveredCatalog, error) {
	var undiscovered *discoveredCatalog = &discoveredCatalog{capture: document, collections: draftCollections{}}

	if discovery == nil {
		return undiscovered, nil
	}

	missing, err := client.missingCollections(ctx, discovery.Collections)

	if err != nil {
		return nil, err
	}

	if !discovery.AllBindings && len(missing) == 0 {
		return undiscovered, nil
	}

	return client.discoverDeclared(ctx, name, dataPlane, document, *discovery, missing)
}

// DiscoverCapture discovers the capture on dataPlane and returns each binding resource by target collection.
func (client *Client) DiscoverCapture(ctx context.Context, name string, dataPlane string, spec catalog.CaptureSpec) (map[string]map[string]any, error) {
	ctx, cancel := client.commandContext(ctx, client.options.ConnectorTimeout)

	defer cancel()

	document, err := client.sealedDocument(ctx, "Discovering capture", name, spec)

	if err != nil {
		return nil, err
	}

	discovered, err := client.discover(ctx, name, dataPlane, document)

	if err != nil {
		return nil, err
	}

	return commoncatalog.ResourcesByTarget(discovered.capture), nil
}
