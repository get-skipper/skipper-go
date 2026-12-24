# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [1.7.0] – 2026-12-24

### Fixed

- Sync no longer appends to the primary sheet a test ID that is already listed in a reference sheet.

### Added

- The report shows where the skip list came from (`source`), lists disabled tests with the optional `owner`, `issue` and `reason` columns, and adds `expired_today` and `stale` (`SKIPPER_STALE_DAYS`).
- `SKIPPER_MAX_QUARANTINE_DAYS` / `SKIPPER_MAX_QUARANTINE_FAIL` limit how long a test can be quarantined.
- Sheets reads are retried up to 3 times on 429, 500, 502, 503 and 504, honouring `Retry-After`, otherwise with exponential backoff and jitter; each retry is logged with `SKIPPER_DEBUG`. Writes are never retried.

## [1.6.0] – 2026-12-23

### Security

- Updated `go.opentelemetry.io/otel` to fix the remaining Dependabot advisory,
  and refreshed the other dependencies.

### Changed

- **Minimum Go version is now 1.26.**

## [1.5.0] – 2026-12-23

### Security

- Updated `golang.org/x/crypto`, `golang.org/x/net`, `golang.org/x/oauth2` and
  `google.golang.org/grpc` to releases that fix the open Dependabot advisories.

### Changed

- **Minimum Go version is now 1.25** (required by the fixed dependencies).

## [1.4.0] – 2026-12-15

### Added

- **`SKIPPER_ACCESS_TOKEN`**: a pre-issued OAuth access token (e.g. from GitHub OIDC +
  Workload Identity Federation) replaces the service-account key, so CI needs no stored
  credential. `testify` treats it as configured credentials. See the README.

## [1.3.5] – 2026-12-15

### Security

- **Read-only runs request the `spreadsheets.readonly` scope**: the full
  `spreadsheets` scope is requested only when `SKIPPER_MODE=sync` (and always by
  `SheetsWriter`). A Viewer share is enough for read-only mode (#7).

## [1.3.4] – 2026-12-15

### Fixed

- **A malformed `disabledUntil` no longer disables quarantine for the whole
  suite**: the bad row is kept as enabled and an always-printed warning names
  the sheet and row; valid rows still apply (#5).
- **Disk cache is keyed by spreadsheet, sheet and reference sheets**: a cache
  for another configuration, or an old file without a key, is ignored. The
  signatures of `WriteDiskCache` / `LoadDiskCache` now take the key (#6).
- **Sync re-reads the sheet right before writing** and recomputes the ids to
  append and the row indexes to delete, so a concurrent change no longer
  duplicates or deletes the wrong row (#9). Run sync from a single job.

## [1.3.3] – 2026-11-11

### Fixed

- **`go get` works for the adapters**: `testing`, `testify` and `ginkgo` now
  require a real `core` version instead of an unresolvable placeholder, and
  every module is tagged (`core/v1.3.3`, `testing/v1.3.3`, …).

## [1.3.2] – 2026-11-11

### Fixed

- **Sync deletes the right rows when the sheet has blank rows**: entries now
  carry their real sheet row index (`TestEntry.Row`), and the writer deletes by
  that index instead of the entry's position in the list (#4).

## [1.2.0] – 2026-04-09

### Fixed

- **Strict `disabledUntil` date parsing**: replaced the lenient multi-format
  parser with a strict `YYYY-MM-DD`-only implementation. Partial dates, locale
  formats, and datetime strings are now rejected immediately with a row-numbered
  error instead of being silently ignored.
- **Timezone-consistent expiry**: dates are now parsed in UTC via
  `time.ParseInLocation` and stored as midnight UTC of the day *after* the given
  date (e.g. `2026-04-01` expires at `2026-04-02T00:00:00Z`). All CI runners
  reach the same expiry instant regardless of their local timezone.
- Empty or whitespace `disabledUntil` values continue to be treated as "not
  disabled" (no error).

## [1.1.0] – 2026-03-28

### Added

- **`SKIPPER_FAIL_OPEN`** (default `true`): when the Google Sheets API is
  unreachable and no usable disk cache exists, `Initialize` returns `nil`
  instead of an error, allowing all tests to run unblocked.
- **`SKIPPER_CACHE_TTL`** (default `300` seconds): after every successful API
  fetch, the resolved cache is persisted to `.skipper-cache.json`. On the next
  `Initialize` call, if the API is unavailable the file is used as a fallback
  as long as it is younger than the configured TTL. Set to `0` to disable disk
  caching entirely.
- **`SKIPPER_SYNC_ALLOW_DELETE`** (default `false`): orphaned rows in the
  Google Sheet are no longer deleted automatically during a sync. Set to `true`
  to opt-in to the previous pruning behaviour and prevent accidental data loss.

## [1.0.0] – 2025-01-01

### Added

- Initial release: `core` module with `SkipperResolver`, `SheetsClient`,
  `SheetsWriter`, and `CacheManager`.
- Adapter modules for the standard `testing` package, `testify/suite`, and
  Ginkgo v2.
- `SKIPPER_MODE` env var (`read-only` / `sync`).
- `SKIPPER_DEBUG` env var for verbose logging.
- Reference-sheet support for shared disabled-test lists.
- Test ID anchoring to workspace/module root via `ScanPackageTests`.

[Unreleased]: https://github.com/get-skipper/skipper-go/compare/v1.7.0...HEAD
[1.7.0]: https://github.com/get-skipper/skipper-go/compare/v1.6.0...v1.7.0
[1.2.0]: https://github.com/get-skipper/skipper-go/compare/v1.1.0...v1.2.0
[1.1.0]: https://github.com/get-skipper/skipper-go/compare/v1.0.0...v1.1.0
[1.0.0]: https://github.com/get-skipper/skipper-go/releases/tag/v1.0.0
