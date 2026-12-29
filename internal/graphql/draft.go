package graphql

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"

	"github.com/estuary/terraform-provider-estuary/internal/catalog"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// draftIDVariable is the variable naming the draft an operation acts on.
const draftIDVariable string = "draftId"

// draftSpec is a catalog entry staged in a draft, deleting the live one when CatalogType and Model are null.
type draftSpec struct {
	CatalogName string          `json:"catalogName"`
	CatalogType *string         `json:"catalogType"`
	Model       json.RawMessage `json:"model"`
	ExpectPubID string          `json:"expectPubId,omitempty"`
}

type createDraftData struct {
	CreateDraft createdJob `json:"createDraft"`
}

type draftSpecsData struct {
	Draft *struct {
		Specs struct {
			Edges []struct {
				Node draftSpec `json:"node"`
			} `json:"edges"`
			PageInfo pageInfo `json:"pageInfo"`
		} `json:"specs"`
	} `json:"draft"`
}

// newDraftSpec returns the draft spec of document, moving its expected publication ID out of the model.
func newDraftSpec(name string, catalogType string, document map[string]any) (draftSpec, error) {
	var model map[string]any = maps.Clone(document)

	expectPubID, _ := model[catalog.ExpectPubIDKey].(string)

	delete(model, catalog.ExpectPubIDKey)

	encodedModel, err := json.Marshal(model)

	if err != nil {
		return draftSpec{}, fmt.Errorf("encoding the %s %s: %w", catalogType, name, err)
	}

	return draftSpec{
		CatalogName: name,
		CatalogType: &catalogType,
		Model:       encodedModel,
		ExpectPubID: expectPubID,
	}, nil
}

func (spec draftSpec) isType(catalogType string) bool {
	return spec.CatalogType != nil && *spec.CatalogType == catalogType
}

// document returns the decoded model of the spec along with its expected publication ID.
func (spec draftSpec) document() (map[string]any, error) {
	document, err := decodeDocument(spec.Model)

	if err != nil {
		return nil, fmt.Errorf("decoding the drafted spec of %s: %w", spec.CatalogName, err)
	}

	if document == nil {
		return nil, fmt.Errorf("the drafted spec of %s is empty", spec.CatalogName)
	}

	if spec.ExpectPubID != "" {
		document[catalog.ExpectPubIDKey] = spec.ExpectPubID
	}

	return document, nil
}

// specBatches splits specs in batches of at most specLimit specs and, unless a single one is larger, byteLimit bytes.
func specBatches(specs []draftSpec, specLimit int, byteLimit int) [][]draftSpec {
	var batches [][]draftSpec
	var batch []draftSpec
	var batchBytes int

	for _, spec := range specs {
		if len(batch) > 0 && (len(batch) == specLimit || batchBytes+len(spec.Model) > byteLimit) {
			batches = append(batches, batch)
			batch = nil
			batchBytes = 0
		}

		batch = append(batch, spec)
		batchBytes += len(spec.Model)
	}

	if len(batch) > 0 {
		batches = append(batches, batch)
	}

	return batches
}

// stageDraft creates a draft holding specs and returns its ID, discarding it on failure.
func (client *Client) stageDraft(ctx context.Context, specs []draftSpec) (string, error) {
	created, err := execute[createDraftData](ctx, client, createDraftOperation, nil)

	if err != nil {
		return "", err
	}

	var draftID string = created.CreateDraft.ID

	for _, batch := range specBatches(specs, client.options.SpecsPerBatch, client.options.BytesPerBatch) {
		if _, err := execute[json.RawMessage](ctx, client, stageDraftSpecsOperation, map[string]any{draftIDVariable: draftID, "specs": batch}); err != nil {
			client.discardDraft(ctx, draftID)

			return "", err
		}
	}

	return draftID, nil
}

// draftSpecs returns every spec of the draft.
func (client *Client) draftSpecs(ctx context.Context, draftID string) ([]draftSpec, error) {
	var specs []draftSpec

	err := paginate(func(cursor *string) (pageInfo, error) {
		page, err := execute[draftSpecsData](ctx, client, draftSpecsOperation, map[string]any{
			draftIDVariable: draftID,
			"after":         cursor,
			"first":         client.options.SpecsPerPage,
		})

		if err != nil {
			return pageInfo{}, err
		}

		if page.Draft == nil {
			return pageInfo{}, fmt.Errorf("the draft %s doesn't exist", draftID)
		}

		for _, edge := range page.Draft.Specs.Edges {
			specs = append(specs, edge.Node)
		}

		return page.Draft.Specs.PageInfo, nil
	})

	return specs, err
}

// discardDraft deletes the draft even when ctx is done, only logging a failure.
func (client *Client) discardDraft(ctx context.Context, draftID string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), client.options.CleanupTimeout)

	defer cancel()

	if _, err := execute[json.RawMessage](ctx, client, deleteDraftOperation, map[string]any{draftIDVariable: draftID}); err != nil {
		tflog.Warn(ctx, "Deleting a draft", map[string]any{"draft": draftID, "error": err.Error()})
	}
}

// processDraft stages document in a private draft, runs process on it and returns every spec the draft then holds.
func (client *Client) processDraft(ctx context.Context, name string, catalogType string, document map[string]any, process func(draftID string) error) ([]draftSpec, error) {
	spec, err := newDraftSpec(name, catalogType, document)

	if err != nil {
		return nil, err
	}

	draftID, err := client.stageDraft(ctx, []draftSpec{spec})

	if err != nil {
		return nil, err
	}

	defer client.discardDraft(ctx, draftID)

	if err := process(draftID); err != nil {
		return nil, err
	}

	return client.draftSpecs(ctx, draftID)
}

// draftedDocument returns the document of the catalogType entry name among the specs of a draft.
func draftedDocument(specs []draftSpec, name string, catalogType string) (map[string]any, error) {
	for _, spec := range specs {
		if spec.CatalogName == name && spec.isType(catalogType) {
			return spec.document()
		}
	}

	return nil, fmt.Errorf("the draft has no %s %s", catalogType, name)
}
