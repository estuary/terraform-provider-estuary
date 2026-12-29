package graphql

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	commonerrors "github.com/estuary/terraform-provider-estuary/internal/commons/errors"
)

// jobKind is a job the control plane runs on a draft, with the statuses that don't fail it.
type jobKind struct {
	name    string
	queued  string
	success string
}

type draftError struct {
	CatalogName string `json:"catalogName"`
	Detail      string `json:"detail"`
}

// jobState is the progress of a job.
type jobState struct {
	status string
	errors []draftError
}

const conflictStatus string = "expectPubIdMismatch"

// failedJob returns the error of a job that ended with state, matching catalog.ErrPublicationConflict on a conflict.
func (client *Client) failedJob(ctx context.Context, kind jobKind, state *jobState) error {
	var message strings.Builder

	fmt.Fprintf(&message, "the %s failed with status %s", kind.name, state.status)

	for _, draftError := range state.errors {
		fmt.Fprintf(&message, "\n- %s: %s", draftError.CatalogName, draftError.Detail)
	}

	var err error = errors.New(client.masked(ctx, message.String()))

	if state.status == conflictStatus {
		return commonerrors.PublicationConflict(err)
	}

	return commonerrors.MarkPublicationConflict(err)
}

// awaitJob polls readState until the job succeeds, failing when it does or when readState returns no state.
func (client *Client) awaitJob(ctx context.Context, kind jobKind, readState func() (*jobState, error)) error {
	var ticker *time.Ticker = time.NewTicker(client.options.PollInterval)

	defer ticker.Stop()

	for {
		state, err := readState()

		if err != nil {
			return err
		}

		if state == nil {
			return fmt.Errorf("the %s doesn't exist", kind.name)
		}

		switch state.status {
		case kind.success:
			return nil
		case kind.queued:
		default:
			return client.failedJob(ctx, kind, state)
		}

		select {
		case <-ticker.C:
		case <-ctx.Done():
			return fmt.Errorf("waiting for the %s: %w", kind.name, ctx.Err())
		}
	}
}
