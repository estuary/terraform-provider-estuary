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
	switch status {
	case http.StatusTooManyRequests:
		return true
	case http.StatusInternalServerError, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return idempotent
	}

	return false
}

func neverSent(err error) bool {
	var networkError *net.OpError

	return errors.As(err, &networkError) && networkError.Op == "dial"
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
