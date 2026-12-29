package httpclient

import (
	"math"
	"testing"
	"time"
)

func TestBackoffStaysUnderItsLimit(test *testing.T) {
	var policy Policy = DefaultPolicy()

	for _, failedRequests := range []int{1, 2, policy.MaxFailures, 100} {
		if delay := policy.backoff(failedRequests); delay < 0 || delay >= policy.BackoffLimit {
			test.Errorf("backoff(%d) = %s, want less than %s", failedRequests, delay, policy.BackoffLimit)
		}
	}

	policy.BackoffStart = math.MaxInt64

	if delay := policy.backoff(1); delay >= policy.BackoffLimit {
		test.Errorf("backoff = %s, want a start over the limit capped", delay)
	}
}

func TestNewClientRequiresPositiveLimits(test *testing.T) {
	var withoutFailures Policy = DefaultPolicy()
	var withoutTimeout Policy = DefaultPolicy()

	withoutFailures.MaxFailures = 0
	withoutTimeout.AttemptTimeout = -time.Second

	for name, policy := range map[string]Policy{"empty": {}, "without failures": withoutFailures, "without timeout": withoutTimeout} {
		if _, err := NewClient("https://api.example.com", nil, policy); err == nil {
			test.Errorf("%s: NewClient didn't fail", name)
		}
	}
}
