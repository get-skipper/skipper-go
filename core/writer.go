package core

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"

	"google.golang.org/api/sheets/v4"
)

// SheetsWriter reconciles a Google Spreadsheet with a set of discovered test IDs.
type SheetsWriter struct {
	config  SkipperConfig
	client  *SheetsClient
	fetchFn func(ctx context.Context) (*FetchAllResult, error) // nil in production; injected in tests
}

// NewSheetsWriter creates a new SheetsWriter.
func NewSheetsWriter(config SkipperConfig) *SheetsWriter {
	return &SheetsWriter{config: config, client: &SheetsClient{config: config, writable: true}}
}

// Sync reconciles the primary sheet with discoveredIDs:
//   - Rows whose test ID is no longer discovered are deleted.
//   - Newly discovered test IDs are appended with an empty disabledUntil.
//
// The sheet is read once to decide whether anything must change and read again
// right before writing, so appended ids and deleted row indexes are computed from
// fresh data. Run sync from a single job: this narrows the race, it does not remove it.
func (w *SheetsWriter) Sync(ctx context.Context, discoveredIDs []string) error {
	Logf("syncing %d discovered test IDs", len(discoveredIDs))

	// First pass only decides whether there is anything to do.
	_, _, rowsToDelete, toAdd, err := w.plan(ctx, discoveredIDs)
	if err != nil {
		return err
	}
	if (len(rowsToDelete) == 0 || !SyncAllowDelete()) && len(toAdd) == 0 {
		return nil
	}

	// Another job (matrix shard, parallel workflow) may have changed the sheet since
	// that read: re-read and recompute before writing.
	result, testIDIdx, rowsToDelete, toAdd, err := w.plan(ctx, discoveredIDs)
	if err != nil {
		return err
	}
	primary := result.Primary
	svc := result.Service

	// Delete rows in descending order to avoid index shifting.
	// Deletion is opt-in: set SKIPPER_SYNC_ALLOW_DELETE=true to enable.
	if len(rowsToDelete) > 0 && SyncAllowDelete() {
		sort.Sort(sort.Reverse(sort.IntSlice(rowsToDelete)))
		var reqs []*sheets.Request
		for _, rowIdx := range rowsToDelete {
			reqs = append(reqs, &sheets.Request{
				DeleteDimension: &sheets.DeleteDimensionRequest{
					Range: &sheets.DimensionRange{
						SheetId:    primary.SheetID,
						Dimension:  "ROWS",
						StartIndex: int64(rowIdx),
						EndIndex:   int64(rowIdx + 1),
					},
				},
			})
		}
		_, err := svc.Spreadsheets.BatchUpdate(w.config.SpreadsheetID, &sheets.BatchUpdateSpreadsheetRequest{
			Requests: reqs,
		}).Context(ctx).Do()
		if err != nil {
			return fmt.Errorf("skipper: batch delete failed: %w", err)
		}
		Logf("deleted %d rows from spreadsheet", len(rowsToDelete))
	} else if len(rowsToDelete) > 0 {
		Logf("skipping deletion of %d orphaned rows (set SKIPPER_SYNC_ALLOW_DELETE=true to enable)", len(rowsToDelete))
	}

	// Append new rows.
	if len(toAdd) > 0 {
		headerLen := len(primary.Header)
		var values [][]any
		for _, id := range toAdd {
			row := make([]any, headerLen)
			for i := range row {
				row[i] = ""
			}
			row[testIDIdx] = id
			values = append(values, row)
		}
		_, err := svc.Spreadsheets.Values.Append(
			w.config.SpreadsheetID,
			primary.SheetName,
			&sheets.ValueRange{Values: values},
		).ValueInputOption("RAW").Context(ctx).Do()
		if err != nil {
			return fmt.Errorf("skipper: append failed: %w", err)
		}
		Logf("appended %d new test IDs to spreadsheet", len(toAdd))
	}

	return nil
}

func (w *SheetsWriter) fetch(ctx context.Context) (*FetchAllResult, error) {
	if w.fetchFn != nil {
		return w.fetchFn(ctx)
	}
	return w.client.FetchAll(ctx)
}

// plan reads the primary sheet and works out which rows to delete (0-based sheet
// indexes) and which ids to append.
func (w *SheetsWriter) plan(ctx context.Context, discoveredIDs []string) (*FetchAllResult, int, []int, []string, error) {
	result, err := w.fetch(ctx)
	if err != nil {
		return nil, 0, nil, nil, fmt.Errorf("skipper: sync fetch failed: %w", err)
	}

	primary := result.Primary

	testIDIdx := indexOf(primary.Header, w.config.testIDColumn())
	if testIDIdx < 0 {
		return nil, 0, nil, nil, fmt.Errorf("skipper: column %q not found in sheet %q", w.config.testIDColumn(), primary.SheetName)
	}

	// Build a map of normalized discovered IDs.
	discoveredSet := make(map[string]struct{}, len(discoveredIDs))
	for _, id := range discoveredIDs {
		discoveredSet[NormalizeTestID(id)] = struct{}{}
	}

	// Derive the set of file paths "owned" by this sync.
	// Each valid test ID has the form "{file} > {title parts...}".
	// We only touch rows belonging to these files so that syncs from
	// different packages (running as separate test binaries) do not
	// overwrite each other's rows.
	ownedFiles := make(map[string]struct{}, len(discoveredIDs))
	// ownedBases holds the base filename of each owned file so that stale
	// entries written with bare filenames (e.g. "skipper_test.go" instead of
	// "ginkgo/skipper_test.go") are also cleaned up during a sync.
	ownedBases := make(map[string]struct{}, len(discoveredIDs))
	for _, id := range discoveredIDs {
		normalized := NormalizeTestID(id)
		if idx := strings.Index(normalized, " > "); idx >= 0 {
			file := normalized[:idx]
			ownedFiles[file] = struct{}{}
			if i := strings.LastIndex(file, "/"); i >= 0 {
				ownedBases[file[i+1:]] = struct{}{}
			} else {
				ownedBases[file] = struct{}{}
			}
		}
	}

	// Build a map of normalized existing IDs → original test ID. Entries includes the
	// reference sheets: an id listed there must not be appended to the primary one.
	existingMap := make(map[string]string, len(result.Entries))
	for _, e := range append(append([]TestEntry{}, primary.Entries...), result.Entries...) {
		existingMap[NormalizeTestID(e.TestID)] = e.TestID
	}

	rowsToDelete := staleRows(primary.Entries, ownedFiles, ownedBases, discoveredSet)

	// Identify test IDs to add (discovered but not in spreadsheet).
	var toAdd []string
	for _, id := range discoveredIDs {
		if _, ok := existingMap[NormalizeTestID(id)]; !ok {
			toAdd = append(toAdd, id)
		}
	}

	return result, testIDIdx, rowsToDelete, toAdd, nil
}

// SyncAllowDelete reports whether orphaned rows should be deleted during Sync.
// Controlled by SKIPPER_SYNC_ALLOW_DELETE (default: false).
func SyncAllowDelete() bool {
	return strings.EqualFold(os.Getenv("SKIPPER_SYNC_ALLOW_DELETE"), "true")
}

// staleRows returns the sheet row indices (0-based; row 0 is the header) to
// delete. A row is deleted when:
//
//	(a) it is malformed (no " > " separator) — leftover from a previous bug, or
//	(b) its file path is owned by this sync and it is no longer discovered.
//
// It uses each entry's real row index, since blank rows are skipped on fetch.
func staleRows(entries []TestEntry, ownedFiles, ownedBases, discoveredSet map[string]struct{}) []int {
	var rows []int
	for _, e := range entries {
		normalized := NormalizeTestID(e.TestID)
		idx := strings.Index(normalized, " > ")
		if idx < 0 {
			// Malformed row — clean it up unconditionally.
			rows = append(rows, e.Row)
			continue
		}
		file := normalized[:idx]
		_, owned := ownedFiles[file]
		if !owned && !strings.Contains(file, "/") {
			// Bare filename (no directory) — check if it's a stale entry for
			// one of our files that was written before path anchoring was fixed.
			_, owned = ownedBases[file]
		}
		if !owned {
			continue // belongs to another package's sync — leave it alone
		}
		if _, ok := discoveredSet[normalized]; !ok {
			rows = append(rows, e.Row)
		}
	}
	return rows
}
