package core

import "encoding/json"

// SkipperConfig holds the complete configuration for a Skipper resolver.
type SkipperConfig struct {
	SpreadsheetID       string
	Credentials         Credentials
	SheetName           string   // empty → use first sheet
	ReferenceSheets     []string // read-only sheets merged into the resolver cache
	TestIDColumn        string   // default: "testId"
	DisabledUntilColumn string   // default: "disabledUntil"
	OwnerColumn         string   // optional column, default: "owner"
	IssueColumn         string   // optional column, default: "issue"
	ReasonColumn        string   // optional column, default: "reason"
}

func (c *SkipperConfig) testIDColumn() string {
	if c.TestIDColumn == "" {
		return "testId"
	}
	return c.TestIDColumn
}

func (c *SkipperConfig) disabledUntilColumn() string {
	if c.DisabledUntilColumn == "" {
		return "disabledUntil"
	}
	return c.DisabledUntilColumn
}

// CacheKey identifies the data source (spreadsheet, sheet, reference sheets) so
// the on-disk cache is never read for a different configuration.
func (c *SkipperConfig) CacheKey() string {
	b, _ := json.Marshal([]any{c.SpreadsheetID, c.SheetName, c.ReferenceSheets})
	return string(b)
}
