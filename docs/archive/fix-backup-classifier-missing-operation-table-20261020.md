# Missing operation-table classifier fix

Task: `fix-backup-classifier-missing-operation-table-20261020`.
Developer submission for independent review; no reviewer approval claimed.

Inspected existing classifier and unit tests, backup authorization fixtures,
failure probes, prior probe/casing reports and S0–S18 STATE/ROADMAP/SURFACE_AUDIT.
No repository or ancestor AGENTS.md was found. Used the supplied host snapshot
to identify pre-existing dirty files. No Git command was run.

## Changes

- `internal/session/export.go`: remove the operation-table requirement from
  content classification. Copies retaining all required sessions/messages
  columns remain sensitive without operation metadata. Preserve SQLite ASCII
  column folding and existing inspection-error behavior.
- `cmd/createcode/serve_backup_classifier_probe_test.go`: convert the missing
  operation-table probe to required classification and foreign-reader 403
  without message/header disclosure. Extend existing owner/admin checks to
  that fixture: non-admin owner denied, admin receives exact fixture bytes.
  Preserve added-column, uppercase-column, unrelated SQLite, malformed-data
  characterization and source export/owner checks.
- This report is the only new file for this task. Both code files were already
  modified/untracked in the host snapshot. No other files were intentionally
  edited; gofmt ran on the two touched Go files. Operational state, usage gates,
  unrelated changes and release blockers remain unchanged.

## Fresh execution

Before product change, after changing the probe expectation:

```powershell
go test -buildvcs=false ./cmd/createcode -run '^TestBackupClassifierFailureProbes$/missing_operation_table$' -count=1 -v -timeout=180s
```

FAIL, exit 1, package 1.922s: `classified = false, want true`.

After product change and gofmt:

```powershell
go test -buildvcs=false ./internal/session ./cmd/createcode -run '^(TestIsDatabaseBackupContent|TestBackupClassifierFailureProbes)$' -count=1 -v -timeout=180s
```

PASS, exit 0: internal/session 1.198s; cmd/createcode 2.351s. All six probe
cases and both owner/admin pairs passed. Missing-operation-table content remains
queryable, the foreign reader and non-admin owner receive 403 without fixture
disclosure, and admin receives exact bytes. ASCII casing, added columns,
unrelated-SQLite exact-byte access, original-backup recognition and source
export/owner preservation checks passed.

Fixtures are disposable synthetic SQLite data; requests use direct httptest
recorders with injected authentication context, without listeners or loopback.
No real user data, credentials, paid APIs, merge, release or unrelated PR action
was used. No broad suite, race, vet, middleware/full-route, browser, Windows
native or hosted CI validation was run. Source preservation checks establish
logical export and owner identity, not byte-for-byte source database equality.

## Remaining risks and independent review

Malformed-view and invalid-page-size fixtures still classify false and return
200 with exact fixture bytes. Their passing characterization assertions record
unresolved disclosure, not safety. Other inspection failures remain untested.
The backup-content boundary is not closed. A coincidental unrelated database
matching every required sessions/messages column will also be restricted;
the overlapping-name unrelated SQLite control remains readable.

Review should assess the narrower schema signature and converted denial tests.
These tests exercise the shared guard and filesystem handler, not authentication
middleware or every classifier consumer. All S0–S18 release blockers, usage
gates and Windows/native/hosted-CI acceptance gaps remain open. Submitted for
the orchestrator's independent review; no STATE/EVENTS transitions performed.
