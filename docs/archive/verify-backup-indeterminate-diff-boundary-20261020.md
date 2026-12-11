# Indeterminate SQLite diff evidence handoff

Task: `verify-backup-indeterminate-diff-boundary-20261020`.

Developer disposition: test-only change prepared for independent review; host
integration execution pending. No product defect reproduced or product fix made.
This is within the S16 Git / S17 backup authorization boundary. It does not close
the authorization boundary, accept any S0–S18 surface, or remove release blockers.

## Inspection

No AGENTS.md was found at repository/ancestor locations or beneath cmd, internal,
docs, or scripts. The supplied host status is the pre-existing change baseline;
no Git command was run against this linked worktree. Existing dirty files,
Director STATE/EVENTS, roadmap, usage gates and release blockers were preserved.

`internal/gitops/gitops_test.go` covers ordinary Diff behavior but has no direct
DiffContains test. Existing `TestDatabaseBackupGitDiffAuthorization` covers
recognized backup working/commit diffs, reader denial, admin access and ordinary
text. `TestBackupClassifierFailureProbes` covers indeterminate SQLite guard and
filesystem denial, owner/admin controls and unrelated SQLite, without Git.

`authorizeBackupDiff` matches any classification other than Unrelated and returns
a generic error on blob-inspection failure. Its consumers are `/api/v1/diff`
(index/worktree) and commit-diff `/api/v1/git/show` (parent/commit). Show also
checks returned content. DiffContains reads complete old/new blobs rather than
relying on unified-diff text. No reproduced defect justified changing these
pre-existing implementations.

## Added evidence specification

`cmd/createcode/serve_backup_diff_indeterminate_test.go` adds
`TestBackupIndeterminateDiffBoundary`. Six disposable repositories cover invalid
page-size SQLite, malformed-schema SQLite, and readable unrelated SQLite, each
on the base and target sides of a modified file. Each repository is checked as
a working diff and then as a committed diff. Direct DiffContains assertions
check the expected content classification before real middleware/handler calls.

Synthetic bearer tokens authenticate a temporary-session owner, foreign reader,
and admin. Protected cases require 403 for owner and foreign reader, individually
check absence of the private marker, SQLite header and full fixture bytes, and
require an observable marker in admin diffs. Unrelated SQLite requires 200 and
its content marker for all three actors. Forced text attributes ensure these
fixtures could disclose content through the diff. Requests use an in-process
HTTP recorder, with no listener. Every Git command in this test targets its own
t.TempDir repository; the test must be executed through the host-authorized
path. Read probes also verify the worktree artifact remains unchanged.

## Checks actually run in this role

```powershell
gofmt -w cmd/createcode/serve_backup_diff_indeterminate_test.go
go test -buildvcs=false ./cmd/createcode -run '^TestBackupClassifierFailureProbes$' -count=1 -v -timeout=180s
go test -buildvcs=false ./internal/session -run '^TestIsDatabaseBackupContent$' -count=1 -v -timeout=180s
```

Both Go commands PASS, exit 0; package times 3.863s and 1.000s respectively.
The cmd command compiled the new test but did not execute its Git-dependent
matrix. The existing classifier probes passed all subtests, including malformed
schema/page-size denial, owner/admin and unrelated-SQLite controls. Formatting
completed successfully.

## Host and independent-review handoff

This role has no exposed host-authorized execution mechanism and cannot elevate
execution. Therefore the new integration test was not run here. The host should
run the following before Reviewer/Director acceptance:

```powershell
go test -buildvcs=false ./cmd/createcode -run '^(TestBackupIndeterminateDiffBoundary|TestDatabaseBackupGitDiffAuthorization|TestBackupClassifierFailureProbes)$' -count=1 -v -timeout=240s
go test -buildvcs=false ./internal/gitops -count=1 -timeout=180s
```

The independent Reviewer should inspect the two new files and host results;
Developer does not approve its own work or start another role cycle. No review
was invoked from this role. Remaining risks include unexecuted integration
assertions, concurrent inspection/response changes, alternate/transformed SQLite
headers, staged-only diffs, deletion/addition/rename/root/merge commits, external
diff configuration, and browser/native behavior. This matrix is deliberately
limited to modified files with base/target sides in ordinary single-parent
history, without merge-parent coverage. No race, full suite, vet,
hosted CI, browser or Wails checks were run. No credentials, paid APIs, real user
data, merge, release or unrelated PR actions were used.

## Host-authorized execution update

The host/controller later executed the requested focused integration suite from
the repository root, outside the Codex role sandbox:

```powershell
go test -buildvcs=false ./cmd/createcode -run '^(TestBackupIndeterminateDiffBoundary|TestDatabaseBackupGitDiffAuthorization|TestBackupClassifierFailureProbes)$' -count=1 -v -timeout=240s
```

PASS, exit 0; package time 17.536s. The indeterminate diff matrix passed all six
base/target invalid-page, invalid-schema, and unrelated-SQLite cases. Existing
working/commit diff authorization and classifier failure probes also passed.
The test used disposable `t.TempDir` repositories and in-process HTTP recorders;
no role attempted Git against the linked worktree. `git diff --check` passed
with only existing line-ending conversion warnings. This resolves the test
execution blocker for this bounded task only; independent review and all other
acceptance limits remain open.

## Host execution of addition/deletion extension

After the test was extended, the host/controller executed the same isolated
focused suite again:

```powershell
go test -buildvcs=false ./cmd/createcode -run '^(TestBackupIndeterminateDiffBoundary|TestDatabaseBackupGitDiffAuthorization|TestBackupClassifierFailureProbes)$' -count=1 -v -timeout=300s
```

PASS, exit 0; package time 28.223s. The extended matrix passed base, target,
addition and deletion variants for invalid-page SQLite, invalid-schema SQLite,
and readable unrelated SQLite (12 fixture-side combinations). Protected
indeterminate content remained denied to owner and foreign reader, admin
visibility remained available, unrelated SQLite remained readable, and the
test's artifact-preservation checks passed. Existing diff-authorization and
classifier probes also passed. This is host-executed evidence for these
disposable single-parent and working-diff cases only; race, staged-only,
rename, root/merge, external diff, native/browser and full-suite coverage remain
unverified.

The Director harness regression test also passed after adding task-scoped
untracked-file snapshots: `pwsh -NoProfile -File
scripts/autonomy/director.test.ps1` reported `Director harness: PASS`. Its linked
worktree fixture confirmed that the Reviewer receives a task-referenced
untracked evidence file while a separate private marker is excluded. This does
not expand product authorization coverage.

## Root/merge read-only audit and rate-limit interruption

Cycle 42 traced root and merge commit handling in `internal/gitops` and
`/api/v1/git/show`. Independent Reviewer approved the bounded source audit.
It found no root/merge blob-enumeration gap for a stable repository revision.
It did identify a conditional, un-reproduced revision race: `Show` captures a
patch from a resolved commit hash, while the handler's authorization path may
resolve the original mutable revision expression again. If the ref moves from
protected commit A to unrelated commit B between those steps, authorization
could inspect B and return the already-captured diff from A. Patch-text
classification does not reliably close this because patch metadata precedes
the SQLite header. The second directory-root discrepancy between output and
inspection paths also needs an isolated control.

No reproduction or code change was made. The proposed next task is a
deterministic disposable repository test that moves the revision between Show
and authorization, including root and merge cases; only a reproduced failure
should trigger a minimal fix that authorizes the exact resolved revision used
for output. Root/merge content coverage and the race remain open acceptance
conditions.

The Codex CLI then reported a usage limit before the Director adjudication.
The formal Director state is `waiting_rate_limit`; the interrupted audit was
not replayed. The separate account usage endpoint still reported ordinary
usage allowed, with the 5-hour window 66% used and weekly window 58% used, so
the CLI's model/service limit and account-level allowance do not align. No
further role cycle was started. Resume only through the Director's supported
usage-gated transition after Codex CLI permits execution again.
