package httpclient

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/mail"
	"strconv"
	"time"
)

func retryableStatus(status int, idempotent bool) bool {
	switch {
	case status == http.StatusTooManyRequests:
		return true
	case status == http.StatusRequestTimeout, status >= http.StatusInternalServerError:
		return idempotent
	default:
		return false
	}
}

func neverSent(err error) bool {
	var networkError *net.OpError

	return errors.As(err, &networkError) && networkError.Op == "dial"
}

// IsPermanent reports whether the request that failed with err would fail the same way if sent again.
func IsPermanent(err error) bool {
	var statusError *StatusError

	if errors.As(err, &statusError) {
		return !retryableStatus(statusError.Status, true)
	}

	return errors.Is(err, ErrUnusableReply)
}

// MayHaveRun reports whether the service may have run the request that failed with err.
func MayHaveRun(err error) bool {
	var statusError *StatusError

	if errors.As(err, &statusError) {
		return retryableStatus(statusError.Status, true) && !retryableStatus(statusError.Status, false)
	}

	return !neverSent(err)
}

func retryAfter(header http.Header) (time.Duration, bool) {
	var requestedDelay string = header.Get("Retry-After")

	if seconds, err := strconv.Atoi(requestedDelay); err == nil {
		return max(time.Duration(seconds)*time.Second, 0), true
	}

	retryTime, err := mail.ParseDate(requestedDelay)

	if err != nil {
		return 0, false
	}

	serverTime, err := mail.ParseDate(header.Get("Date"))

	if err != nil {
		serverTime = time.Now()
	}

	return max(retryTime.Sub(serverTime), 0), true
}

func wait(ctx context.Context, delay time.Duration) error {
	var timer *time.Timer = time.NewTimer(delay)

	defer timer.Stop()

	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
