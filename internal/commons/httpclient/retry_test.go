package httpclient

import (
	"net/http"
	"testing"
	"time"
)

func TestRetryAfter(test *testing.T) {
	expectations := map[string]struct {
		header http.Header
		delay  time.Duration
		found  bool
	}{
		"missing":           {http.Header{}, 0, false},
		"invalid":           {http.Header{"Retry-After": {"soon"}}, 0, false},
		"seconds":           {http.Header{"Retry-After": {"7"}}, 7 * time.Second, true},
		"negative seconds":  {http.Header{"Retry-After": {"-7"}}, 0, true},
		"RFC 2822 date":     {http.Header{"Retry-After": {"Tue, 1 Dec 2026 10:00:09 +0000"}, "Date": {"Tue, 1 Dec 2026 10:00:00 +0000"}}, 9 * time.Second, true},
		"HTTP date":         {http.Header{"Retry-After": {"Tue, 01 Dec 2026 10:00:09 GMT"}, "Date": {"Tue, 01 Dec 2026 10:00:00 GMT"}}, 9 * time.Second, true},
		"date already past": {http.Header{"Retry-After": {"Tue, 1 Dec 2026 10:00:00 +0000"}, "Date": {"Tue, 1 Dec 2026 10:00:09 +0000"}}, 0, true},
	}

	for name, expected := range expectations {
		if delay, found := retryAfter(expected.header); delay != expected.delay || found != expected.found {
			test.Errorf("%s: retryAfter = %s, %t, want %s, %t", name, delay, found, expected.delay, expected.found)
		}
	}
}
