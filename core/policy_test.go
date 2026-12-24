package core

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

// enabledAt is the instant a test disabled through today+n runs again.
func enabledAt(n int) *time.Time {
	t := time.Now().UTC().Truncate(day).AddDate(0, 0, n+1)
	return &t
}

func TestReportSourceMetadataAndAges(t *testing.T) {
	old := DiskCacheFile
	DiskCacheFile = filepath.Join(t.TempDir(), "cache.json")
	t.Cleanup(func() { DiskCacheFile = old })
	t.Setenv("SKIPPER_CACHE_TTL", "300")
	t.Setenv("SKIPPER_FAIL_OPEN", "true")
	t.Setenv("SKIPPER_STALE_DAYS", "30")
	t.Setenv("SKIPPER_MAX_QUARANTINE_DAYS", "")

	owner := Metadata{Owner: "ann"}
	entries := []TestEntry{
		{TestID: "a", DisabledUntil: enabledAt(2), Metadata: owner},
		{TestID: "today", DisabledUntil: enabledAt(-1)},
		{TestID: "recent", DisabledUntil: enabledAt(-31)},
		{TestID: "old", DisabledUntil: enabledAt(-32)},
	}
	for _, tt := range []struct {
		source string
		fetch  func(context.Context) (*FetchAllResult, error)
	}{
		{SourceAPI, func(context.Context) (*FetchAllResult, error) { return &FetchAllResult{Entries: entries}, nil }},
		{SourceCache, fetchError}, // reads what the API run wrote
	} {
		r := NewResolverWithFetch(tt.fetch)
		if err := r.Initialize(context.Background()); err != nil {
			t.Fatal(err)
		}
		report := GenerateReport(r)
		want := SuppressedTest{"a", enabledAt(2).Add(-day).Format(time.DateOnly), owner}
		if report.Source != tt.source || len(report.Tests) != 1 || report.Tests[0] != want {
			t.Errorf("%s: %+v", tt.source, report)
		}
		if len(report.ExpiredToday) != 1 || report.ExpiredToday[0] != "today" ||
			len(report.Stale) != 1 || report.Stale[0] != "old" {
			t.Errorf("%s: expired %v stale %v", tt.source, report.ExpiredToday, report.Stale)
		}
	}

	DiskCacheFile = filepath.Join(t.TempDir(), "none.json")
	r := NewResolverWithFetch(fetchError)
	if err := r.Initialize(context.Background()); err != nil || GenerateReport(r).Source != SourceFailOpen {
		t.Errorf("fail-open: %q %v", r.Source(), err)
	}
}

func TestCheckMaxQuarantine(t *testing.T) {
	entries := map[string]*time.Time{"ok": enabledAt(10), "long": enabledAt(11), "none": nil}
	t.Setenv("SKIPPER_MAX_QUARANTINE_FAIL", "true")
	for limit, fails := range map[string]bool{"": false, "11": false, "10": true} {
		t.Setenv("SKIPPER_MAX_QUARANTINE_DAYS", limit)
		if err := checkMaxQuarantine(entries, time.Now()); (err != nil) != fails {
			t.Errorf("limit %q: %v", limit, err)
		}
	}
}

func TestAddMetadata(t *testing.T) {
	rows := [][]any{{"testId", " owner ", "why"}, {"a", " ann ", "flaky"}, {"b"}}
	entries := []TestEntry{{TestID: "a", Row: 1}, {TestID: "b", Row: 2}}
	addMetadata(entries, toStringSlice(rows[0]), rows, SkipperConfig{ReasonColumn: "why"})
	if entries[0].Metadata != (Metadata{Owner: "ann", Reason: "flaky"}) || entries[1].Metadata != (Metadata{}) {
		t.Errorf("%+v", entries)
	}
}
