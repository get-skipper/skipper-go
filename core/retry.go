package core

import (
	"context"
	"errors"
	"math/rand/v2"
	"slices"
	"strconv"
	"time"

	"google.golang.org/api/googleapi"
)

const readAttempts = 4

var retryStatuses = []int{429, 500, 502, 503, 504}

// retryDelay is the wait before retry number retry (from 0): Retry-After when
// given, else 0.5s, 1s, 2s plus jitter.
func retryDelay(retry int, retryAfter string) time.Duration {
	// shortcut: only the delta-seconds form of Retry-After; the date form falls back to backoff.
	if seconds, err := strconv.Atoi(retryAfter); err == nil && seconds > 0 {
		return time.Duration(min(seconds, 60)) * time.Second
	}
	base := 500 * time.Millisecond << retry
	return base + rand.N(base)
}

// retryRead repeats a Sheets read on quota and transient server errors. Never use
// it for writes: repeating an append or a row deletion could corrupt the sheet.
func retryRead[T any](ctx context.Context, read func() (T, error)) (T, error) {
	for retry := 0; ; retry++ {
		value, err := read()
		var apiErr *googleapi.Error
		if retry == readAttempts-1 || !errors.As(err, &apiErr) || !slices.Contains(retryStatuses, apiErr.Code) {
			return value, err
		}
		delay := retryDelay(retry, apiErr.Header.Get("Retry-After"))
		Logf("Sheets API returned %d; retry %d/%d in %v", apiErr.Code, retry+1, readAttempts-1, delay)
		select {
		case <-ctx.Done():
			return value, err
		case <-after(delay):
		}
	}
}

// after is replaced in tests.
var after = time.After
