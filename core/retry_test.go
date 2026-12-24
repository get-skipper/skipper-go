package core

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"google.golang.org/api/googleapi"
)

func TestRetryDelay(t *testing.T) {
	if got := retryDelay(0, "2"); got != 2*time.Second {
		t.Errorf("Retry-After: got %v", got)
	}
	if got := retryDelay(0, "3600"); got != time.Minute {
		t.Errorf("cap: got %v", got)
	}
	if got := retryDelay(2, "soon"); got < 2*time.Second || got >= 4*time.Second {
		t.Errorf("backoff: got %v", got)
	}
}

func TestRetryRead(t *testing.T) {
	var delays []time.Duration
	after = func(d time.Duration) <-chan time.Time {
		delays = append(delays, d)
		c := make(chan time.Time, 1)
		c <- time.Time{}
		return c
	}
	t.Cleanup(func() { after = time.After })

	quota := &googleapi.Error{Code: 429, Header: http.Header{"Retry-After": {"3"}}}
	for _, tt := range []struct {
		name  string
		errs  []error // one per call; nil afterwards
		calls int
		ok    bool
	}{
		{"429 twice then success", []error{quota, quota}, 3, true},
		{"gives up after four attempts", []error{quota, quota, quota, quota, quota}, 4, false},
		{"403 is not retried", []error{&googleapi.Error{Code: 403}}, 1, false},
		{"network errors are not retried", []error{errors.New("boom")}, 1, false},
	} {
		delays = nil
		calls := 0
		_, err := retryRead(context.Background(), func() (int, error) {
			calls++
			if calls <= len(tt.errs) {
				return 0, tt.errs[calls-1]
			}
			return 1, nil
		})
		if calls != tt.calls || (err == nil) != tt.ok || len(delays) != tt.calls-1 {
			t.Errorf("%s: calls=%d delays=%v err=%v", tt.name, calls, delays, err)
		}
	}
}
