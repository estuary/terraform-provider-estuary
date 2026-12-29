package httpclient

import (
	"errors"
	"math/rand/v2"
	"net/http"
	"time"
)

// Policy bounds the duration, the retries and the response size of each request.
type Policy struct {
	AttemptTimeout time.Duration
	RequestTimeout time.Duration
	BackoffStart   time.Duration
	BackoffLimit   time.Duration
	MaxFailures    int
	ResponseLimit  int64
}

func (policy Policy) validate() error {
	if min(policy.AttemptTimeout, policy.RequestTimeout, policy.BackoffStart, policy.BackoffLimit) <= 0 || policy.MaxFailures <= 0 || policy.ResponseLimit <= 0 {
		return errors.New("every limit of the HTTP policy must be positive")
	}

	return nil
}

func (policy Policy) backoff(failedRequests int) time.Duration {
	var longestDelay time.Duration = min(policy.BackoffStart, policy.BackoffLimit)

	for range failedRequests - 1 {
		longestDelay = min(longestDelay*2, policy.BackoffLimit)
	}

	return rand.N(longestDelay)
}

func (policy Policy) retryDelay(header http.Header, failedRequests int) time.Duration {
	if requestedDelay, found := retryAfter(header); found {
		return requestedDelay
	}

	return policy.backoff(failedRequests)
}

// DefaultPolicy returns the policy for the Estuary services.
func DefaultPolicy() Policy {
	return Policy{
		AttemptTimeout: time.Minute,
		RequestTimeout: 5 * time.Minute,
		BackoffStart:   500 * time.Millisecond,
		BackoffLimit:   10 * time.Second,
		MaxFailures:    5,
		ResponseLimit:  64 << 20,
	}
}
