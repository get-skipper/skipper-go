package core

// Runs conformance/cases.json, shared by every Skipper port (the master copy is in
// get-skipper/skipper).

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"google.golang.org/api/sheets/v4"
)

type conformanceCases struct {
	Normalize []struct{ Input, Expected string }
	Dates     []struct {
		Cell     string
		Expected *string
	}
	Merge []struct {
		Name       string
		Primary    [][]string
		References [][][]string
		Expected   map[string]*string
	}
	Fallback []struct {
		Name, Cache, Fetch, Source string
		FailOpen, Enabled          bool
	}
	Sync []struct {
		Name                           string
		Primary, Reference, Discovered []string
		AllowDelete                    bool
		DeletedRows                    []int
		Appended                       []string
	}
}

// Read at package load: some cases change the working directory.
var conformanceData, conformanceErr = os.ReadFile("../conformance/cases.json")

func loadConformance(t *testing.T) conformanceCases {
	t.Helper()
	if conformanceErr != nil {
		t.Fatal(conformanceErr)
	}
	var cases conformanceCases
	if err := json.Unmarshal(conformanceData, &cases); err != nil {
		t.Fatal(err)
	}
	return cases
}

// conformanceEntries parses one-column or two-column rows as a sheet would.
func conformanceEntries(rows [][]string) []TestEntry {
	raw := [][]any{{"testId", "disabledUntil"}}
	for _, r := range rows {
		raw = append(raw, []any{r[0], r[1]})
	}
	return parseEntries("s", raw[1:], 0, 1, -1)
}

func conformanceInstant(until *time.Time) *string {
	if until == nil {
		return nil
	}
	s := until.UTC().Format(time.RFC3339)
	return &s
}

func TestConformanceNormalizeAndDates(t *testing.T) {
	cases := loadConformance(t)
	for _, c := range cases.Normalize {
		if got := NormalizeTestID(c.Input); got != c.Expected {
			t.Errorf("normalize %q = %q, want %q", c.Input, got, c.Expected)
		}
	}
	for _, c := range cases.Dates {
		got := conformanceInstant(conformanceEntries([][]string{{"a > t", c.Cell}})[0].DisabledUntil)
		if !reflect.DeepEqual(got, c.Expected) {
			want, _ := json.Marshal(c.Expected)
			have, _ := json.Marshal(got)
			t.Errorf("date %q: got %s, want %s", c.Cell, have, want)
		}
	}
}

func TestConformanceMerge(t *testing.T) {
	for _, c := range loadConformance(t).Merge {
		t.Run(c.Name, func(t *testing.T) {
			merged := mergeEntries(nil, conformanceEntries(c.Primary))
			for _, ref := range c.References {
				merged = mergeEntries(merged, conformanceEntries(ref))
			}
			got := map[string]*string{}
			for _, e := range merged {
				got[NormalizeTestID(e.TestID)] = conformanceInstant(e.DisabledUntil)
			}
			if !reflect.DeepEqual(got, c.Expected) {
				want, _ := json.Marshal(c.Expected)
				have, _ := json.Marshal(got)
				t.Errorf("got %s, want %s", have, want)
			}
		})
	}
}

func TestConformanceFallback(t *testing.T) {
	until := time.Date(2999, 1, 2, 0, 0, 0, 0, time.UTC)
	ok := func(context.Context) (*FetchAllResult, error) {
		return &FetchAllResult{Entries: []TestEntry{{TestID: "a > t", DisabledUntil: &until}}}, nil
	}
	down := func(context.Context) (*FetchAllResult, error) { return nil, errors.New("API down") }

	for _, c := range loadConformance(t).Fallback {
		t.Run(c.Name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			t.Setenv("SKIPPER_CACHE_TTL", "300")
			t.Setenv("SKIPPER_FAIL_OPEN", strconv.FormatBool(c.FailOpen))
			config := SkipperConfig{SpreadsheetID: "sheet-id", SheetName: "primary"}

			if c.Cache != "none" {
				seed := config
				if c.Cache == "other-config" {
					seed.SheetName = "other"
				}
				r := NewSkipperResolver(seed)
				r.fetchFn = ok
				if err := r.Initialize(context.Background()); err != nil {
					t.Fatal(err)
				}
			}
			if c.Cache == "expired" {
				var entry diskCacheEntry
				data, err := os.ReadFile(DiskCacheFile)
				if err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal(data, &entry); err != nil {
					t.Fatal(err)
				}
				entry.WrittenAt = time.Unix(0, 0)
				data, _ = json.Marshal(entry)
				if err := os.WriteFile(DiskCacheFile, data, 0o600); err != nil {
					t.Fatal(err)
				}
			}

			r := NewSkipperResolver(config)
			r.fetchFn = down
			if c.Fetch == "ok" {
				r.fetchFn = ok
			}
			err := r.Initialize(context.Background())
			if c.Source == "error" {
				if err == nil {
					t.Fatal("want an error")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if r.Source() != c.Source || r.IsTestEnabled("a > t") != c.Enabled {
				t.Errorf("source %q enabled %v, want %q %v", r.Source(), r.IsTestEnabled("a > t"), c.Source, c.Enabled)
			}
		})
	}
}

func TestConformanceSync(t *testing.T) {
	rows := func(ids []string) [][]string {
		var out [][]string
		for _, id := range ids {
			out = append(out, []string{id, ""})
		}
		return out
	}
	for _, c := range loadConformance(t).Sync {
		t.Run(c.Name, func(t *testing.T) {
			t.Setenv("SKIPPER_SYNC_ALLOW_DELETE", strconv.FormatBool(c.AllowDelete))
			svc, _, bodies := recordingService(t)
			primary := conformanceEntries(rows(c.Primary))
			fetch, _ := fetchResults(svc, &FetchAllResult{
				Primary: SheetFetchResult{SheetName: "primary", Header: []string{"testId", "disabledUntil"}, Entries: primary},
				Entries: mergeEntries(mergeEntries(nil, primary), conformanceEntries(rows(c.Reference))),
			})
			w := &SheetsWriter{config: SkipperConfig{SpreadsheetID: "id"}, fetchFn: fetch}
			if err := w.Sync(context.Background(), c.Discovered); err != nil {
				t.Fatal(err)
			}

			deleted, appended := []int{}, []string{}
			for _, body := range *bodies {
				if strings.Contains(body, "deleteDimension") {
					var req sheets.BatchUpdateSpreadsheetRequest
					if err := json.Unmarshal([]byte(body), &req); err != nil {
						t.Fatal(err)
					}
					for _, r := range req.Requests {
						deleted = append(deleted, int(r.DeleteDimension.Range.StartIndex))
					}
					continue
				}
				var values sheets.ValueRange
				if err := json.Unmarshal([]byte(body), &values); err != nil {
					t.Fatal(err)
				}
				for _, row := range values.Values {
					appended = append(appended, row[0].(string))
				}
			}
			if !reflect.DeepEqual(deleted, c.DeletedRows) || !reflect.DeepEqual(appended, c.Appended) {
				t.Errorf("deleted %v appended %v, want %v %v", deleted, appended, c.DeletedRows, c.Appended)
			}
		})
	}
}
