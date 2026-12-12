# Backup classifier column-case fix

Task: `fix-backup-classifier-column-case-20261020`. Developer submission for
independent review; reviewer approval and boundary closure are not claimed.

Inspected the existing classifier, classifier unit test, backup authorization
fixtures, failure probes and their report, shared guard, and S0–S18 autonomy
STATE/ROADMAP/SURFACE_AUDIT. No AGENTS.md was found in the relevant repository
paths or ancestors. The supplied host snapshot identifies pre-existing changes;
no Git command was run. Operational state, usage gates and release blockers
were left unchanged.

## Changes

- `internal/session/export.go`: select `lower(name)` from `pragma_table_info`.
  SQLite's built-in ASCII case folding matches its identifier lookup semantics
  for the required ASCII column names; it avoids broader Unicode folding.
  Required tables/columns and inspection-error policy remain unchanged.
- `cmd/createcode/serve_backup_classifier_probe_test.go`: change the existing
  uppercase-column case from unsafe-allowance characterization to required
  classification and non-admin 403 responses without the synthetic message or
  SQLite header. Check the non-admin owner's denial and admin's exact-byte read.
  Add a direct-handler unrelated SQLite control with overlapping table names.
  Preserve source export/owner checks and explicitly label unresolved probes.
- This report is the only new file for this task. The two code files were
  already dirty/untracked in the host snapshot; existing unrelated work remains.
  The earlier probe report records historical pre-fix results and is unchanged.

## Executed checks

Before the product fix:

```powershell
go test -buildvcs=false ./cmd/createcode -run '^TestBackupClassifierFailureProbes$/uppercase_column' -count=1 -v -timeout=180s
```

FAIL, exit 1: `classified = false, want true` (package 2.242s).

After the fix, with the final probe assertions and unrelated SQLite control:

```powershell
go test -buildvcs=false ./internal/session ./cmd/createcode -run '^(TestIsDatabaseBackupContent|TestBackupClassifierFailureProbes)$' -count=1 -v -timeout=180s
```

PASS, exit 0: internal/session 1.495s; cmd/createcode 2.450s. All six probe
cases passed, including uppercase owner/admin subtests. The existing unit test
also passed its original-backup, unrelated-SQLite and non-database controls.
Ran gofmt on the modified probe file.

Tests used disposable synthetic SQLite files and direct httptest requests and
recorders, with no listener, loopback connection, real credential, paid API or
real user data. No broad suite, race, vet, hosted CI, middleware integration,
browser or native acceptance run was performed.

## Remaining risks and review scope

Missing `temporary_session_operations`, an invalid unrelated view, and invalid
page-size bytes still produce classifier false and filesystem 200 with exact
fixture bytes. Their passing probes characterize unresolved fail-open behavior;
they do not certify authorization safety. The malformed fixtures do not establish
normal SQL readability. Other inspection/deserialization failure modes remain
untested. A casing fix alone does not close the backup-content boundary.

Owner coverage confirms a non-admin session owner cannot read a full backup;
source session export and owner identity remain unchanged. Admin reads retain
exact-byte behavior. Ordinary owner workspace HTTP behavior was inspected but
its listener-based test was not run under this task's non-loopback restriction.
The direct-handler checks inject authentication context and do not validate
authentication/scope middleware or every consumer of the shared classifier.

Independent review should assess ASCII normalization and the converted denial
assertions while retaining the unresolved cases. All S0–S18 release blockers,
including hosted CI and Windows/native acceptance gaps, remain open. No merge,
release, unrelated PR change, or external message was performed.
