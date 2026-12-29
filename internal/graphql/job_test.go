package graphql

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/estuary/terraform-provider-estuary/internal/commons/httpclient"
	"github.com/estuary/terraform-provider-estuary/internal/estuarytest"
)

func TestAwaitJobThroughOutages(test *testing.T) {
	const pollInterval time.Duration = time.Second
	const outageTimeout time.Duration = 5 * time.Second

	var queued *jobState = &jobState{status: publicationJob.queued}
	var succeeded *jobState = &jobState{status: publicationJob.success}
	var outage error = operationFailure{error: errors.New("pool timed out while waiting for an open connection"), transient: true}
	var unavailable error = &httpclient.StatusError{Status: 503}
	var unauthorized error = &httpclient.StatusError{Status: 401}
	var forbidden error = operationFailure{error: errors.New("access denied (FORBIDDEN)")}

	type read struct {
		state *jobState
		err   error
	}

	expectations := map[string]struct {
		reads     []read
		wantReads int
		wantError error
	}{
		"short outage":      {[]read{{nil, outage}, {nil, unavailable}, {succeeded, nil}}, 3, nil},
		"separate outages":  {[]read{{nil, outage}, {nil, outage}, {nil, outage}, {queued, nil}, {nil, outage}, {nil, outage}, {nil, outage}, {succeeded, nil}}, 8, nil},
		"lasting outage":    {[]read{{queued, nil}, {nil, unavailable}}, 6, unavailable},
		"expired token":     {[]read{{queued, nil}, {nil, unauthorized}}, 2, unauthorized},
		"permission denied": {[]read{{queued, nil}, {nil, forbidden}}, 2, forbidden},
		"unusable reply":    {[]read{{queued, nil}, {nil, httpclient.ErrUnusableReply}}, 2, httpclient.ErrUnusableReply},
	}

	for name, expected := range expectations {
		test.Run(name, func(test *testing.T) {
			synctest.Test(test, func(test *testing.T) {
				var reads int
				var client *Client = &Client{options: Options{APIToken: estuarytest.Token, PollInterval: pollInterval, OutageTimeout: outageTimeout}}

				var err error = client.awaitJob(context.Background(), publicationJob, func() (*jobState, error) {
					var current read = expected.reads[min(reads, len(expected.reads)-1)]

					reads++

					return current.state, current.err
				})

				if !errors.Is(err, expected.wantError) || reads != expected.wantReads {
					test.Errorf("error = %v after %d reads, want %v after %d", err, reads, expected.wantError, expected.wantReads)
				}
			})
		})
	}
}

func TestAwaitJobInterrupted(test *testing.T) {
	synctest.Test(test, func(test *testing.T) {
		var client *Client = &Client{options: Options{APIToken: estuarytest.Token, PollInterval: time.Second, OutageTimeout: time.Minute}}

		ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)

		defer cancel()

		var err error = client.awaitJob(ctx, publicationJob, func() (*jobState, error) { return &jobState{status: publicationJob.queued}, nil })

		if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "may still finish") {
			test.Errorf("error = %v, want the deadline and that the publication may still finish", err)
		}
	})
}
