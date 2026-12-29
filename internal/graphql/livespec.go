package graphql

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/estuary/terraform-provider-estuary/internal/catalog"
	commoncatalog "github.com/estuary/terraform-provider-estuary/internal/commons/catalog"
)

// Catalog types of the control plane.
const (
	captureType         string = "capture"
	collectionType      string = "collection"
	materializationType string = "materialization"
)

// liveSpec is a published catalog entry, its Model empty unless queried.
type liveSpec struct {
	CatalogType   string          `json:"catalogType"`
	LastPubID     string          `json:"lastPubId"`
	DataPlaneName string          `json:"dataPlaneName"`
	Model         json.RawMessage `json:"model"`
}

type liveSpecsData struct {
	LiveSpecs struct {
		Edges []struct {
			Node struct {
				CatalogName string    `json:"catalogName"`
				LiveSpec    *liveSpec `json:"liveSpec"`
			} `json:"node"`
		} `json:"edges"`
		PageInfo pageInfo `json:"pageInfo"`
	} `json:"liveSpecs"`
}

// liveSpecs returns the live specs of names by catalog name, without the ones that don't exist.
func (client *Client) liveSpecs(ctx context.Context, names []string, withModel bool) (map[string]liveSpec, error) {
	var liveSpecs map[string]liveSpec = map[string]liveSpec{}

	if len(names) == 0 {
		return liveSpecs, nil
	}

	err := paginate(func(cursor *string) (pageInfo, error) {
		page, err := execute[liveSpecsData](ctx, client, liveSpecsOperation, map[string]any{
			"names":     names,
			"after":     cursor,
			"first":     client.options.SpecsPerPage,
			"withModel": withModel,
		})

		if err != nil {
			return pageInfo{}, err
		}

		for _, edge := range page.LiveSpecs.Edges {
			if live := edge.Node.LiveSpec; live != nil && (!withModel || !isNull(live.Model)) {
				liveSpecs[edge.Node.CatalogName] = *live
			}
		}

		return page.LiveSpecs.PageInfo, nil
	})

	if err != nil {
		return nil, fmt.Errorf("reading live specs: %w", err)
	}

	return liveSpecs, nil
}

// missingCollections returns the collections of names Estuary doesn't have, in order.
func (client *Client) missingCollections(ctx context.Context, names []string) ([]string, error) {
	liveSpecs, err := client.liveSpecs(ctx, names, false)

	if err != nil {
		return nil, err
	}

	return commoncatalog.UndefinedCollections(names, func(name string) bool {
		_, found := liveSpecs[name]

		return found
	}), nil
}

// ReadSpec returns the live spec of a capture or materialization, secrets still encrypted, nil when it doesn't exist.
func (client *Client) ReadSpec(ctx context.Context, name string) (map[string]any, error) {
	ctx, cancel := client.commandContext(ctx, client.options.CommandTimeout)

	defer cancel()

	liveSpecs, err := client.liveSpecs(ctx, []string{name}, true)

	if err != nil {
		return nil, err
	}

	live, found := liveSpecs[name]

	if !found {
		return nil, nil
	}

	if live.CatalogType != captureType && live.CatalogType != materializationType {
		return nil, fmt.Errorf("%s is a %s, not a capture or a materialization", name, live.CatalogType)
	}

	spec, err := decodeDocument(live.Model)

	if err != nil {
		return nil, fmt.Errorf("decoding the live spec of %s: %w", name, err)
	}

	if _, isList := spec[catalog.BindingsKey].([]any); !isList {
		return nil, fmt.Errorf("the live spec of %s has no bindings list", name)
	}

	if live.CatalogType == materializationType {
		updateDeprecated(spec)
	}

	spec[catalog.ExpectPubIDKey] = live.LastPubID

	return spec, nil
}

// ReadDataPlane returns the name of the data plane the live entry runs in, empty without an entry or a name.
func (client *Client) ReadDataPlane(ctx context.Context, name string) (string, error) {
	ctx, cancel := client.commandContext(ctx, client.options.CommandTimeout)

	defer cancel()

	liveSpecs, err := client.liveSpecs(ctx, []string{name}, false)

	return liveSpecs[name].DataPlaneName, err
}
