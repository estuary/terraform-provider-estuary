package httpclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// Client sends JSON requests to one service and retries transient failures.
type Client struct {
	host       *url.URL
	headers    http.Header
	httpClient *http.Client
	policy     Policy
}

// Request is one JSON POST, retried after an ambiguous failure only when Idempotent is true. FailedReply, optional,
// reports whether the body of a 2xx response holds such a failure.
type Request struct {
	Path        string
	Body        any
	Idempotent  bool
	FailedReply func(body []byte) bool
}

// response is an HTTP response whose body was already read.
type response struct {
	status int
	header http.Header
	body   []byte
}

// StatusError is the error of a response with a status other than 2xx.
type StatusError struct {
	Path   string
	Status int
	Body   []byte
}

// ErrUnusableReply marks a reply that would come back the same if the request were sent again.
var ErrUnusableReply error = errors.New("the reply can't be used")

var errResponseTooLarge error = fmt.Errorf("%w: the response is larger than the client accepts", ErrUnusableReply)

var errFailedReply error = errors.New("the service answered that it failed")

func secureURL(target *url.URL) bool {
	var host string = target.Hostname()

	if host == "" {
		return false
	}

	if target.Scheme == "https" {
		return true
	}

	return target.Scheme == "http" && (host == "localhost" || net.ParseIP(host).IsLoopback())
}

func redirectTarget(current *url.URL, header http.Header) (*url.URL, error) {
	var location string = header.Get("Location")

	if location == "" {
		return nil, errors.New("the service redirected without a Location")
	}

	next, err := current.Parse(location)

	if err != nil {
		return nil, fmt.Errorf("parsing the redirect: %w", err)
	}

	if next.Scheme != current.Scheme || next.Host != current.Host {
		return nil, fmt.Errorf("refusing the redirect to another host, %s", next.Host)
	}

	return next, nil
}

func statusError(path string, received *response) error {
	return &StatusError{
		Path:   path,
		Status: received.status,
		Body:   received.body,
	}
}

// Error describes the failed request, leaving Body out because it may hold secrets.
func (err *StatusError) Error() string {
	return fmt.Sprintf("POST %s: status %d %s", err.Path, err.Status, http.StatusText(err.Status))
}

func (client *Client) attempt(ctx context.Context, target *url.URL, requestBody []byte) (*response, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, target.String(), bytes.NewReader(requestBody))

	if err != nil {
		return nil, err
	}

	maps.Copy(request.Header, client.headers)

	request.Header.Set("Content-Type", "application/json")

	httpResponse, err := client.httpClient.Do(request)

	if err != nil {
		return nil, err
	}

	defer func() { _ = httpResponse.Body.Close() }()

	responseBody, err := io.ReadAll(io.LimitReader(httpResponse.Body, client.policy.ResponseLimit+1))

	if err != nil {
		return nil, fmt.Errorf("reading the response: %w", err)
	}

	if int64(len(responseBody)) > client.policy.ResponseLimit {
		return nil, errResponseTooLarge
	}

	return &response{
		status: httpResponse.StatusCode,
		header: httpResponse.Header,
		body:   responseBody,
	}, nil
}

func (request Request) retriesReply(body []byte) bool {
	return request.Idempotent && request.FailedReply != nil && request.FailedReply(body)
}

// Post sends request and returns the body of its 2xx response, retrying what is safe to retry. A FailedReply that
// outlasts the retries is returned as any other body.
func (client *Client) Post(ctx context.Context, request Request) ([]byte, error) {
	var backoffDelay time.Duration

	var failedRequests int = 0
	var target *url.URL = client.host.JoinPath(request.Path)

	requestBody, err := json.Marshal(request.Body)

	if err != nil {
		return nil, fmt.Errorf("encoding the request to %s: %w", request.Path, err)
	}

	ctx, cancel := context.WithTimeout(ctx, client.policy.RequestTimeout)

	defer cancel()

	for {
		received, err := client.attempt(ctx, target, requestBody)

		switch {
		case err != nil:
			var retry bool = request.Idempotent || neverSent(err)

			failedRequests++

			if !retry || failedRequests >= client.policy.MaxFailures || ctx.Err() != nil || errors.Is(err, errResponseTooLarge) {
				return nil, fmt.Errorf("POST %s, attempt %d: %w", request.Path, failedRequests, err)
			}

			backoffDelay = client.policy.backoff(failedRequests)

		case received.status >= http.StatusOK && received.status < http.StatusMultipleChoices:
			failedRequests++

			if !request.retriesReply(received.body) || failedRequests >= client.policy.MaxFailures {
				return received.body, nil
			}

			backoffDelay = client.policy.backoff(failedRequests)
			err = errFailedReply

		case received.status == http.StatusTemporaryRedirect:
			redirected, redirectErr := redirectTarget(target, received.header)

			if redirectErr != nil {
				return nil, fmt.Errorf("%w: %w", statusError(request.Path, received), redirectErr)
			}

			target = redirected
			backoffDelay = client.policy.retryDelay(received.header, 1)
			err = statusError(request.Path, received)

		default:
			failedRequests++
			err = statusError(request.Path, received)

			if !retryableStatus(received.status, request.Idempotent) || failedRequests >= client.policy.MaxFailures {
				return nil, err
			}

			backoffDelay = client.policy.retryDelay(received.header, failedRequests)
		}

		tflog.Debug(ctx, "Retrying the request", map[string]any{
			"path":     request.Path,
			"failures": failedRequests,
			"delay":    backoffDelay.String(),
			"error":    err.Error(),
		})

		if waitErr := wait(ctx, backoffDelay); waitErr != nil {
			return nil, fmt.Errorf("POST %s: %w while waiting to retry: %w", request.Path, waitErr, err)
		}
	}
}

// NewClient returns a client of the service at host that sends headers on every request, bounded by policy.
func NewClient(host string, headers http.Header, policy Policy) (*Client, error) {
	if err := policy.validate(); err != nil {
		return nil, err
	}

	parsed, err := url.Parse(host)

	if err != nil {
		return nil, fmt.Errorf("parsing the service URL: %w", err)
	}

	if !secureURL(parsed) {
		return nil, fmt.Errorf("the service URL %q must use https, or http on localhost", host)
	}

	return &Client{
		host:    parsed,
		headers: headers.Clone(),
		httpClient: &http.Client{
			Timeout: policy.AttemptTimeout,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		policy: policy,
	}, nil
}
