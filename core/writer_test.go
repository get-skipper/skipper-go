package core

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"google.golang.org/api/option"
	"google.golang.org/api/sheets/v4"
)

// ---- SKIPPER_SYNC_ALLOW_DELETE -----------------------------------------------

func TestSyncAllowDelete_DefaultIsFalse(t *testing.T) {
	t.Setenv("SKIPPER_SYNC_ALLOW_DELETE", "")
	if SyncAllowDelete() {
		t.Error("expected SyncAllowDelete() == false when env var is unset")
	}
}

func TestSyncAllowDelete_ExplicitTrue(t *testing.T) {
	t.Setenv("SKIPPER_SYNC_ALLOW_DELETE", "true")
	if !SyncAllowDelete() {
		t.Error("expected SyncAllowDelete() == true")
	}
}

func TestSyncAllowDelete_CaseInsensitive(t *testing.T) {
	t.Setenv("SKIPPER_SYNC_ALLOW_DELETE", "TRUE")
	if !SyncAllowDelete() {
		t.Error("expected SyncAllowDelete() == true for uppercase value")
	}
}

func TestSyncAllowDelete_ExplicitFalse(t *testing.T) {
	t.Setenv("SKIPPER_SYNC_ALLOW_DELETE", "false")
	if SyncAllowDelete() {
		t.Error("expected SyncAllowDelete() == false")
	}
}

func TestSyncAllowDelete_ArbitraryStringIsFalse(t *testing.T) {
	t.Setenv("SKIPPER_SYNC_ALLOW_DELETE", "yes")
	if SyncAllowDelete() {
		t.Error("expected SyncAllowDelete() == false for non-'true' string")
	}
}

// ---- staleRows ----------------------------------------------------------------

func TestStaleRows_UsesRealRowIndexWithBlankRows(t *testing.T) {
	// Sheet: 0 header, 1 "a.go > keep", 2 blank (skipped on fetch), 3 "a.go > gone".
	entries := []TestEntry{
		{TestID: "a.go > keep", Row: 1},
		{TestID: "a.go > gone", Row: 3},
	}
	set := func(keys ...string) map[string]struct{} {
		m := map[string]struct{}{}
		for _, k := range keys {
			m[k] = struct{}{}
		}
		return m
	}
	got := staleRows(entries, set("a.go"), set("a.go"), set("a.go > keep"))
	if len(got) != 1 || got[0] != 3 {
		t.Fatalf("expected [3], got %v", got)
	}
}

// ---- Sync: re-read before write ----------------------------------------------

// recordingService returns a Sheets service backed by an httptest server that
// records "METHOD path" of every write request it receives.
func recordingService(t *testing.T) (*sheets.Service, *[]string, *[]string) {
	t.Helper()
	var calls, bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		calls = append(calls, r.Method+" "+r.URL.Path)
		bodies = append(bodies, string(b))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)
	svc, err := sheets.NewService(context.Background(), option.WithEndpoint(srv.URL), option.WithoutAuthentication())
	if err != nil {
		t.Fatal(err)
	}
	return svc, &calls, &bodies
}

func fetchResults(svc *sheets.Service, results ...*FetchAllResult) (func(context.Context) (*FetchAllResult, error), *int) {
	n := 0
	return func(context.Context) (*FetchAllResult, error) {
		r := results[min(n, len(results)-1)]
		n++
		r.Service = svc
		return r, nil
	}, &n
}

func sheetResult(entries ...TestEntry) *FetchAllResult {
	return &FetchAllResult{Primary: SheetFetchResult{
		SheetName: "S", SheetID: 7, Header: []string{"testId"}, Entries: entries,
	}}
}

func TestSync_SkipsAppendWhenAnotherJobAddedTheID(t *testing.T) {
	svc, calls, _ := recordingService(t)
	fn, n := fetchResults(svc,
		sheetResult(),
		sheetResult(TestEntry{TestID: "a.go > t", Row: 1}),
	)
	w := &SheetsWriter{fetchFn: fn}
	if err := w.Sync(context.Background(), []string{"a.go > t"}); err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 0 {
		t.Errorf("expected no writes, got %v", *calls)
	}
	if *n != 2 {
		t.Errorf("expected 2 reads, got %d", *n)
	}
}

func TestSync_DeletesByRowIndexOfFreshRead(t *testing.T) {
	t.Setenv("SKIPPER_SYNC_ALLOW_DELETE", "true")
	svc, calls, bodies := recordingService(t)
	fn, _ := fetchResults(svc,
		sheetResult(TestEntry{TestID: "a.go > gone", Row: 1}),
		// a row was inserted above "gone" between the two reads
		sheetResult(TestEntry{TestID: "a.go > keep", Row: 1}, TestEntry{TestID: "a.go > gone", Row: 2}),
	)
	w := &SheetsWriter{fetchFn: fn}
	if err := w.Sync(context.Background(), []string{"a.go > keep"}); err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 1 || !strings.Contains((*bodies)[0], `"startIndex":2`) {
		t.Errorf("expected one batchUpdate deleting row 2, got %v %v", *calls, *bodies)
	}
}

func TestSync_ReadsOnceWhenUpToDate(t *testing.T) {
	svc, _, _ := recordingService(t)
	fn, n := fetchResults(svc, sheetResult(TestEntry{TestID: "a.go > t", Row: 1}))
	w := &SheetsWriter{fetchFn: fn}
	if err := w.Sync(context.Background(), []string{"a.go > t"}); err != nil {
		t.Fatal(err)
	}
	if *n != 1 {
		t.Errorf("expected 1 read, got %d", *n)
	}
}
