package httpclient

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

type reply struct {
	status int
	header map[string]string
	body   string
	err    error
}

type fakeTransport struct {
	replies  []reply
	requests []string
}

func (transport *fakeTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	requestBody, err := io.ReadAll(request.Body)

	if err != nil {
		return nil, err
	}

	var received reply = transport.replies[min(len(transport.requests), len(transport.replies)-1)]
	var header http.Header = http.Header{}

	transport.requests = append(transport.requests, request.URL.String()+" "+request.Header.Get("Authorization")+" "+string(requestBody))

	for name, value := range received.header {
		header.Set(name, value)
	}

	if received.err != nil {
		return nil, received.err
	}

	return &http.Response{
		StatusCode: received.status,
		Header:     header,
		Body:       io.NopCloser(strings.NewReader(received.body)),
		Request:    request,
	}, nil
}

func TestPostRetries(test *testing.T) {
	var provisional map[string]string = map[string]string{
		"Location":    "/api/graphql?started=1",
		"Date":        "Tue, 1 Dec 2026 10:00:00 +0000",
		"Retry-After": "Tue, 1 Dec 2026 10:00:24 +0000",
	}
	var success reply = reply{status: 200, body: "done"}

	expectations := map[string]struct {
		replies    []reply
		idempotent bool
		failed     bool
		requests   int
		status     int
		cause      error
		text       string
		shortest   time.Duration
		longest    time.Duration
	}{
		"idempotent after 503":        {replies: []reply{{status: 503}, {status: 503}, success}, idempotent: true, requests: 3, longest: 2 * time.Second},
		"not idempotent after 503":    {replies: []reply{{status: 503}}, requests: 1, status: 503},
		"gives up":                    {replies: []reply{{status: 500}}, idempotent: true, requests: 5, status: 500, longest: 10 * time.Second},
		"proxy error":                 {replies: []reply{{status: 522}, success}, idempotent: true, requests: 2, longest: time.Second},
		"request timeout":             {replies: []reply{{status: 408}, success}, idempotent: true, requests: 2, longest: time.Second},
		"failed reply":                {replies: []reply{{status: 200, body: "failed"}, success}, idempotent: true, requests: 2, longest: time.Second},
		"failed reply until the end":  {replies: []reply{{status: 200, body: "failed"}}, idempotent: true, failed: true, requests: 5, longest: 10 * time.Second},
		"not idempotent failed reply": {replies: []reply{{status: 200, body: "failed"}}, failed: true, requests: 1},
		"rate limited":                {replies: []reply{{status: 429, header: map[string]string{"Retry-After": "5"}}, success}, requests: 2, shortest: 5 * time.Second, longest: 5 * time.Second},
		"unauthorized":                {replies: []reply{{status: 401}}, idempotent: true, requests: 1, status: 401},
		"provisional":                 {replies: []reply{{status: 307, header: provisional}, success}, requests: 2, shortest: 24 * time.Second, longest: 24 * time.Second},
		"provisional until deadline":  {replies: []reply{{status: 307, header: provisional}}, requests: 13, status: 307, cause: context.DeadlineExceeded, shortest: DefaultPolicy().RequestTimeout, longest: DefaultPolicy().RequestTimeout},
		"redirect to another host":    {replies: []reply{{status: 307, header: map[string]string{"Location": "https://other.example.com/"}}}, idempotent: true, requests: 1, status: 307, text: "refusing the redirect"},
		"redirect without a location": {replies: []reply{{status: 307}}, idempotent: true, requests: 1, status: 307, text: "without a Location"},
		"response too large":          {replies: []reply{{status: 200, body: strings.Repeat("x", int(DefaultPolicy().ResponseLimit)+1)}}, idempotent: true, requests: 1, cause: errResponseTooLarge},
		"idempotent connection lost":  {replies: []reply{{err: io.ErrUnexpectedEOF}, success}, idempotent: true, requests: 2, longest: time.Second},
		"connection lost":             {replies: []reply{{err: io.ErrUnexpectedEOF}}, requests: 1, cause: io.ErrUnexpectedEOF},
		"never connected":             {replies: []reply{{err: &net.OpError{Op: "dial", Err: io.EOF}}, success}, requests: 2, longest: time.Second},
	}

	for name, expected := range expectations {
		test.Run(name, func(test *testing.T) {
			synctest.Test(test, func(test *testing.T) {
				var transport *fakeTransport = &fakeTransport{replies: expected.replies}
				var started time.Time = time.Now()

				client, err := NewClient("https://api.example.com", http.Header{"Authorization": {"Bearer token"}}, DefaultPolicy())

				if err != nil {
					test.Fatal(err)
				}

				client.httpClient.Transport = transport

				body, err := client.Post(context.Background(), Request{
					Path:        "/api/graphql",
					Body:        map[string]int{"id": 1},
					Idempotent:  expected.idempotent,
					FailedReply: func(body []byte) bool { return string(body) == "failed" },
				})

				if elapsed := time.Since(started); elapsed < expected.shortest || elapsed > expected.longest {
					test.Errorf("took %s, want between %s and %s", elapsed, expected.shortest, expected.longest)
				}

				if len(transport.requests) != expected.requests {
					test.Errorf("sent %d requests, want %d", len(transport.requests), expected.requests)
				}

				for index, request := range transport.requests {
					if !strings.HasPrefix(request, "https://api.example.com/api/graphql") || !strings.HasSuffix(request, ` Bearer token {"id":1}`) {
						test.Errorf("request %d = %q, want the same path, headers and body", index, request)
					}
				}

				if expected.status == 0 && expected.cause == nil && expected.text == "" {
					if err != nil || (string(body) == "failed") != expected.failed {
						test.Errorf("body = %q, error = %v, want a failed reply = %t", body, err, expected.failed)
					}

					return
				}

				var failure *StatusError

				if err == nil || !strings.Contains(err.Error(), expected.text) || expected.cause != nil && !errors.Is(err, expected.cause) {
					test.Errorf("error = %v, want %q and %v", err, expected.text, expected.cause)
				}

				if expected.status != 0 && (!errors.As(err, &failure) || failure.Status != expected.status) {
					test.Errorf("error = %v, want status %d", err, expected.status)
				}
			})
		})
	}
}

func TestPostLimitsRequestsOfLongerOperations(test *testing.T) {
	synctest.Test(test, func(test *testing.T) {
		var started time.Time = time.Now()

		client, err := NewClient("https://api.example.com", nil, DefaultPolicy())

		if err != nil {
			test.Fatal(err)
		}

		client.httpClient.Transport = &fakeTransport{replies: []reply{{status: 429, header: map[string]string{"Retry-After": "3600"}}}}

		ctx, cancel := context.WithTimeout(context.Background(), 4*DefaultPolicy().RequestTimeout)

		defer cancel()

		if _, err := client.Post(ctx, Request{Path: "/api/graphql"}); !errors.Is(err, context.DeadlineExceeded) || time.Since(started) != DefaultPolicy().RequestTimeout {
			test.Errorf("error = %v after %s, want the limit of the policy", err, time.Since(started))
		}
	})
}

func TestPostFollowsTheRedirectLocation(test *testing.T) {
	synctest.Test(test, func(test *testing.T) {
		var transport *fakeTransport = &fakeTransport{replies: []reply{
			{status: 307, header: map[string]string{"Location": "/api/graphql?started=1", "Retry-After": "1"}},
			{status: 200},
		}}

		client, err := NewClient("https://api.example.com", nil, DefaultPolicy())

		if err != nil {
			test.Fatal(err)
		}

		client.httpClient.Transport = transport

		if _, err := client.Post(context.Background(), Request{Path: "/api/graphql"}); err != nil {
			test.Fatal(err)
		}

		if !strings.HasPrefix(transport.requests[1], "https://api.example.com/api/graphql?started=1 ") {
			test.Errorf("second request = %q, want the redirect location", transport.requests[1])
		}
	})
}

func TestStatusErrorLeavesTheBodyOut(test *testing.T) {
	var err error = &StatusError{Path: "/v1/encrypt-config", Status: 400, Body: []byte("password")}

	if err.Error() != "POST /v1/encrypt-config: status 400 Bad Request" {
		test.Errorf("error = %q, want it without the body", err)
	}
}

func TestFailureOutcomes(test *testing.T) {
	expectations := map[string]struct {
		err        error
		permanent  bool
		mayHaveRun bool
	}{
		"redirected":       {err: &StatusError{Status: 307}, permanent: true},
		"bad request":      {err: &StatusError{Status: 400}, permanent: true},
		"unauthorized":     {err: &StatusError{Status: 401}, permanent: true},
		"request timeout":  {err: &StatusError{Status: 408}, mayHaveRun: true},
		"rate limited":     {err: &StatusError{Status: 429}},
		"gateway timeout":  {err: &StatusError{Status: 504}, mayHaveRun: true},
		"proxy error":      {err: &StatusError{Status: 522}, mayHaveRun: true},
		"response too big": {err: errResponseTooLarge, permanent: true, mayHaveRun: true},
		"connection lost":  {err: io.ErrUnexpectedEOF, mayHaveRun: true},
		"never connected":  {err: &net.OpError{Op: "dial", Err: io.EOF}},
	}

	for name, expected := range expectations {
		var err error = fmt.Errorf("sending: %w", expected.err)

		if permanent, mayHaveRun := IsPermanent(err), MayHaveRun(err); permanent != expected.permanent || mayHaveRun != expected.mayHaveRun {
			test.Errorf("%s: permanent = %t, may have run = %t, want %t and %t", name, permanent, mayHaveRun, expected.permanent, expected.mayHaveRun)
		}
	}
}

func TestNewClientRequiresASecureURL(test *testing.T) {
	expectations := map[string]bool{
		"https://api.example.com":  true,
		"http://localhost:8080":    true,
		"http://127.0.0.1:8080":    true,
		"http://api.example.com":   false,
		"ftp://api.example.com":    false,
		"https://":                 false,
		"":                         false,
		"https://api.example.com%": false,
	}

	for host, accepted := range expectations {
		if _, err := NewClient(host, nil, DefaultPolicy()); (err == nil) != accepted {
			test.Errorf("%q: error = %v, want accepted = %t", host, err, accepted)
		}
	}
}
