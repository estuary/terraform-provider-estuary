package graphql

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/estuary/terraform-provider-estuary/internal/catalog"
	commoncatalog "github.com/estuary/terraform-provider-estuary/internal/commons/catalog"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// lockFailureDetail explains a lockFailure.
const lockFailureDetail string = "another publication changed it while this one was running, so apply again"

var publicationJob jobKind = jobKind{name: "publication", queued: "queued", success: "success"}

type createPublicationData struct {
	CreatePublication createdJob `json:"createPublication"`
}

// lockFailure is a spec another publication changed before this one could commit.
type lockFailure struct {
	CatalogName string `json:"catalogName"`
}

type publicationData struct {
	Publication *struct {
		Status struct {
			Type         string        `json:"type"`
			LockFailures []lockFailure `json:"lockFailures"`
		} `json:"status"`
		Errors []draftError `json:"errors"`
	} `json:"publication"`
}

// runPublication publishes the draft, or only validates it with dryRun, and waits for the outcome.
func (client *Client) runPublication(ctx context.Context, draftID string, dataPlane string, dryRun bool) error {
	created, err := execute[createPublicationData](ctx, client, createPublicationOperation, map[string]any{
		draftIDVariable: draftID,
		"dryRun":        dryRun,
		"dataPlane":     optional(dataPlane),
	})

	if err != nil && mayHaveRun(err) {
		return fmt.Errorf("creating the publication, which may still finish: %w", err)
	}

	if err != nil {
		return err
	}

	return client.awaitJob(ctx, publicationJob, func() (*jobState, error) {
		current, err := execute[publicationData](ctx, client, publicationOperation, map[string]any{"id": created.CreatePublication.ID})

		if err != nil || current.Publication == nil {
			return nil, err
		}

		var state *jobState = &jobState{status: current.Publication.Status.Type, errors: current.Publication.Errors}

		for _, failure := range current.Publication.Status.LockFailures {
			state.errors = append(state.errors, draftError{CatalogName: failure.CatalogName, Detail: lockFailureDetail})
		}

		return state, nil
	})
}

// publishDraft publishes specs in a new draft, which Estuary deletes on success.
func (client *Client) publishDraft(ctx context.Context, specs []draftSpec, dataPlane string) error {
	draftID, err := client.stageDraft(ctx, specs)

	if err != nil {
		return err
	}

	if err := client.runPublication(ctx, draftID, dataPlane, false); err != nil {
		client.discardDraft(ctx, draftID)

		return err
	}

	return nil
}

// publish publishes the specs that differ from the live ones, dataPlane applying only to new entries.
func (client *Client) publish(ctx context.Context, specs []draftSpec, dataPlane string) error {
	var names []string
	var changedSpecs []draftSpec

	for _, spec := range specs {
		names = append(names, spec.CatalogName)
	}

	liveSpecs, err := client.liveSpecs(ctx, names)

	if err != nil {
		return err
	}

	for _, spec := range specs {
		if !sameDocument(spec.Model, liveSpecs[spec.CatalogName].Model) {
			changedSpecs = append(changedSpecs, spec)
		}
	}

	if len(changedSpecs) == 0 {
		tflog.Debug(ctx, "Skipping a publication without changes", map[string]any{"names": strings.Join(names, ", ")})

		return nil
	}

	return client.publishDraft(ctx, changedSpecs, dataPlane)
}

// resetSpec returns the draft spec dataflow resetting the collection name, without an expected publication ID.
func resetSpec(name string, currentModel json.RawMessage) (draftSpec, error) {
	var model map[string]json.RawMessage
	var catalogType string = collectionType

	if isNull(currentModel) {
		return draftSpec{}, fmt.Errorf("the collection %s to reset doesn't exist", name)
	}

	if err := json.Unmarshal(currentModel, &model); err != nil {
		return draftSpec{}, fmt.Errorf("decoding the collection %s to reset: %w", name, err)
	}

	model[catalog.ResetKey] = json.RawMessage("true")

	resetModel, err := json.Marshal(model)

	return draftSpec{
		CatalogName: name,
		CatalogType: &catalogType,
		Model:       resetModel,
	}, err
}

// addResets marks each collection of resets to dataflow reset, adding the live spec of the undiscovered ones.
func (client *Client) addResets(ctx context.Context, collections draftCollections, resets []string) error {
	liveSpecs, err := client.liveSpecs(ctx, commoncatalog.UndefinedCollections(resets, collections.Defined))

	if err != nil {
		return err
	}

	for _, name := range resets {
		var currentModel json.RawMessage = collections[name].Model

		if live, found := liveSpecs[name]; found && live.CatalogType == collectionType {
			currentModel = live.Model
		}

		if collections[name], err = resetSpec(name, currentModel); err != nil {
			return err
		}
	}

	return nil
}

// PublishCapture publishes the capture spec, dataflow resetting the resets collections. With discovery, it discovers
// the capture on dataPlane first, to define the collections Estuary doesn't have yet.
func (client *Client) PublishCapture(ctx context.Context, name string, dataPlane string, spec catalog.CaptureSpec, resets []string, discovery *catalog.Discovery) error {
	ctx, cancel := client.commandContext(ctx, client.options.ConnectorTimeout)

	defer cancel()

	document, err := client.sealedDocument(ctx, "Publishing capture", name, spec)

	if err != nil {
		return err
	}

	completed, err := client.completeCapture(ctx, name, dataPlane, document, discovery)

	if err != nil {
		return err
	}

	if err := client.addResets(ctx, completed.collections, resets); err != nil {
		return err
	}

	capture, err := newDraftSpec(name, captureType, completed.capture)

	if err != nil {
		return err
	}

	var specs []draftSpec = []draftSpec{capture}

	for _, collection := range slices.Sorted(maps.Keys(completed.collections)) {
		specs = append(specs, completed.collections[collection])
	}

	return client.publish(ctx, specs, dataPlane)
}

// PublishMaterialization publishes the materialization spec, a new one being created in dataPlane.
func (client *Client) PublishMaterialization(ctx context.Context, name string, dataPlane string, spec catalog.MaterializationSpec) error {
	ctx, cancel := client.commandContext(ctx, client.options.ConnectorTimeout)

	defer cancel()

	document, err := client.sealedDocument(ctx, "Publishing materialization", name, spec)

	if err != nil {
		return err
	}

	materialization, err := newDraftSpec(name, materializationType, document)

	if err != nil {
		return err
	}

	return client.publish(ctx, []draftSpec{materialization}, dataPlane)
}

// DeleteCatalogEntry deletes a capture or materialization, whatever its data plane.
func (client *Client) DeleteCatalogEntry(ctx context.Context, name string) error {
	ctx, cancel := client.commandContext(ctx, client.options.CommandTimeout)

	defer cancel()

	liveSpecs, err := client.liveSpecs(ctx, []string{name})

	if err != nil {
		return err
	}

	live, found := liveSpecs[name]

	if !found {
		return fmt.Errorf("the catalog entry %s to delete doesn't exist", name)
	}

	return client.publishDraft(ctx, []draftSpec{{CatalogName: name, ExpectPubID: live.LastPubID}}, "")
}
