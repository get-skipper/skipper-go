package core

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Where a resolver loaded its skip list from.
const (
	SourceAPI      = "api"
	SourceCache    = "cache"
	SourceFailOpen = "fail-open"
)

// Metadata holds the optional spreadsheet columns that describe a quarantine.
type Metadata struct {
	Owner  string `json:"owner,omitempty"`
	Issue  string `json:"issue,omitempty"`
	Reason string `json:"reason,omitempty"`
}

const day = 24 * time.Hour

// daysFromEnv returns a positive whole number from the environment, or 0 when
// the variable is unset or invalid.
func daysFromEnv(name string) int {
	raw := os.Getenv(name)
	if raw == "" {
		return 0
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		Alert(fmt.Sprintf("%s must be a positive whole number; ignoring %q", name, raw))
		return 0
	}
	return n
}

// checkMaxQuarantine applies SKIPPER_MAX_QUARANTINE_DAYS: it warns about dates
// further ahead than the limit, or fails with SKIPPER_MAX_QUARANTINE_FAIL=true.
// Each date is the instant the test is enabled again (end of the last day).
func checkMaxQuarantine(entries map[string]*time.Time, now time.Time) error {
	limit := daysFromEnv("SKIPPER_MAX_QUARANTINE_DAYS")
	if limit == 0 {
		return nil
	}
	today := now.UTC().Truncate(day)
	var tooLong []string
	for id, until := range entries {
		// The stored instant is midnight after the last disabled day.
		if until != nil && int(until.Sub(today)/day)-1 > limit {
			tooLong = append(tooLong, id)
		}
	}
	if len(tooLong) == 0 {
		return nil
	}
	slices.Sort(tooLong)
	msg := fmt.Sprintf("%d test(s) disabled for more than %d days (SKIPPER_MAX_QUARANTINE_DAYS): %s",
		len(tooLong), limit, strings.Join(tooLong, ", "))
	if os.Getenv("SKIPPER_MAX_QUARANTINE_FAIL") == "true" {
		return fmt.Errorf("skipper: %s", msg)
	}
	Alert(msg)
	return nil
}
