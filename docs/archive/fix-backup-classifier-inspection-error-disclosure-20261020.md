# Backup classifier inspection-error disclosure fix

Task: `fix-backup-classifier-inspection-error-disclosure-20261020`.
Developer submission for independent review; reviewer acceptance is pending.

Inspected repository/ancestor instruction locations (no AGENTS.md found), the
malformed-database probes and prior reports, classifier/unit test, shared guards,
all guard call sites, DiffContains, and autonomy STATE/ROADMAP/S0–S18 audit.
The supplied host snapshot identifies pre-existing changes. No Git command ran.

## Exact task changes

- `internal/session/export.go`: introduce explicit indeterminate, unrelated and
  recognized classifications. SQLite open/connection/deserialization/query/scan/
  iteration/row-close errors return indeterminate. Keep the positive-recognition
  bool wrapper for compatibility; authorization uses the explicit classification.
- `cmd/createcode/workspace_authorization.go`: both the shared read guard and
  DiffContains predicate restrict every classification except unrelated for
  authenticated non-admin subjects. Admin and tokenless-local early returns stay.
- `cmd/createcode/serve_backup_classifier_probe_test.go`: replace fail-open
  characterization with denial assertions, assert explicit classifications,
  extend owner/admin checks to all five transformed fixtures, retain unrelated
  SQLite access and logical source export/ownership checks.
- `docs/archive/fix-backup-classifier-inspection-error-disclosure-20261020.md`: this report.

The first three files were already dirty/untracked in the supplied snapshot;
this task extends their existing changes. Other snapshot files, operational
STATE/EVENTS, usage gates and release blockers were not edited.

## Reproduction and checks

Before product changes, changed the existing probes to require non-admin denial:

```powershell
go test -buildvcs=false ./cmd/createcode -run '^TestBackupClassifierFailureProbes/(invalid_view|invalid_page_size)$' -count=1 -v -timeout=180s
```

FAIL, exit 1, package 2.071s: both fixtures reported `allowed=true classified=false`.
A second overlapping invocation also failed (3.142s). An initial attempted
Python edit could not launch the Windows app alias; the edit was applied with
PowerShell before either test compiled the denial assertions. Neither run used
modified product code. The malformed view produced SQLite schema error 11;
invalid page-size bytes produced error 26. Both deserialize successfully and
retain synthetic message bytes; normal SQL readability is not claimed.

Initial post-fix checks, both exit 0:

```powershell
go test -buildvcs=false ./cmd/createcode -run '^TestBackupClassifierFailureProbes$' -count=1 -v -timeout=180s
go test -buildvcs=false ./internal/session -run '^TestIsDatabaseBackupContent$' -count=1 -v -timeout=180s
```

PASS, package 2.613s and 0.989s respectively. After adding row-close error
handling, final verification uses:

```powershell
go test -buildvcs=false ./cmd/createcode ./internal/session -run '^(TestBackupClassifierFailureProbes|TestIsDatabaseBackupContent)$' -count=1 -v -timeout=180s
```

PASS, exit 0: cmd/createcode 2.750s; internal/session 1.145s. All five transformed fixtures, owner/admin subtests, unrelated SQLite control and existing classifier unit test passed.

Tests use disposable synthetic SQLite stores and direct httptest requests and
recorders; no listener, loopback, real user data, credentials, paid provider or
Git fixture is used. Foreign read-scoped subjects and the source session owner
must receive 403 without message marker or SQLite header from the guard and
filesystem handler. Admin receives exact bytes. Added-column, uppercase-column
and missing-operation-table protections remain covered, with readable unrelated
SQLite allowed byte-for-byte. Source export and temporary owner remain logically
unchanged; byte-for-byte source database preservation is not asserted.

## Scope and remaining risks

Read-guard consumers inspected: attachment render, templates, update/changelog
reads, filesystem read, Git text/show results, lifecycle changelog reads. The
separate diff guard uses the same restrictive classification predicate, including
base/target blobs supplied by DiffContains. Only the shared read guard and direct
filesystem path were exercised here. No Git/diff execution, full route/middleware
stack, broad suite, race, vet, standalone build, frontend, browser, native Wails
or hosted CI validation was performed. gofmt was run on the three changed Go files.

Unreadable unrelated SQLite bearing the recognized SQLite header now also
requires admin; this conservative denial is intentional. Header-damaged content
without that prefix and readable partial schemas missing required session/message
columns remain outside these probes. Cancellation, unsupported driver interface,
actual deserialization failure and resource exhaustion were not injected. Existing
bool API still means positive recognition only; future authorization consumers
must use the explicit classification. This does not claim complete boundary
closure or S0–S18 acceptance. All existing release blockers remain open.

No merge, release, PR changes, external messages or destructive actions occurred.
The host orchestrator should arrange independent review; this Developer has not
approved its own work or changed operational acceptance state.