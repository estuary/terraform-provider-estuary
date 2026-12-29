package graphql

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	commonerrors "github.com/estuary/terraform-provider-estuary/internal/commons/errors"
	"github.com/hashicorp/terraform-plugin-log/tflog"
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

// awaitJob polls readState until the job succeeds, returning an error once it fails or is missing. Failed reads repeat
// for up to OutageTimeout, unless permanent, as the job runs on while the API can't answer.
func (client *Client) awaitJob(ctx context.Context, kind jobKind, readState func() (*jobState, error)) error {
	var ticker *time.Ticker = time.NewTicker(client.options.PollInterval)

	defer ticker.Stop()

	var lastRead time.Time = time.Now()

	for {
		state, err := readState()

		switch {
		case err != nil && (isPermanent(err) || ctx.Err() != nil || time.Since(lastRead) >= client.options.OutageTimeout):
			return fmt.Errorf("reading the status of the %s, which may still finish: %w", kind.name, err)
		case err != nil:
			tflog.Warn(ctx, "Reading the status of the "+kind.name+" again", map[string]any{"error": err.Error()})
		case state == nil:
			return fmt.Errorf("the %s doesn't exist", kind.name)
		case state.status == kind.success:
			return nil
		case state.status == kind.queued:
			lastRead = time.Now()
		default:
			return client.failedJob(ctx, kind, state)
		}

		select {
		case <-ticker.C:
		case <-ctx.Done():
			return fmt.Errorf("waiting for the %s, which may still finish: %w", kind.name, ctx.Err())
		}
	}
}
