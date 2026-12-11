# Git show authorization snapshot regression

Task: `probe-git-show-authorization-snapshot-20261020`, bounded to S16/S17.

Prepared an expected-security regression, not an executed reproduction. No
production fix was made: host-authorized disposable Git execution is unavailable
in this role, so the required reproduction-before-fix condition remains unmet.
No Git command was run in this role, including against the linked worktree.

Inspection found no AGENTS.md in the repository hidden-file search or checked
ancestor locations. Read the existing Git show handler, authorization guards,
Gitops Show/DiffContains, backup classifier, existing backup regressions,
roadmap and prior host/audit evidence. The prior interrupted root/merge audit
already identifies the conditional mutable-ref race; it was not replayed.
Existing tests cover stable revisions, not deterministic movement at this
boundary. The supplied host snapshot is the pre-existing dirty-file baseline.

Only these files were added:

- `cmd/createcode/serve_git_show_snapshot_test.go`
- `docs/archive/probe-git-show-authorization-snapshot-20261020.md`

The test uses synthetic backups and disposable repositories, with root,
single-parent and two-parent merge shapes. Stable DiffContains controls check
that captured A is protected (or ordinary for the negative control) and B is
unrelated. Forced text attributes make the private marker observable in A's
patch; the test also checks that patch text alone classifies as unrelated.
A test-only context intercepts the first authorizeBackupRead auth lookup and
updates the probe ref from A to B synchronously, after Show returns. It checks
that injection actually ran and B is the resulting ref. No sleeps, background
mutation, production hooks or command-count assumptions are used.

Protected non-admin requests must return 403 without private marker, SQLite
header or full backup bytes; admin requests must return the exact captured A
revision and patch. Ordinary A controls require the same captured-A response for
both actors. Artifact bytes must remain unchanged. The handler is invoked
directly with authenticated context; this isolates handler behavior and does
not validate bearer middleware or workspace ownership. The injection depends
on the guard's stack frame and auth lookup; its explicit moved assertion fails
if refactoring prevents injection rather than silently passing a stable test.

Checks actually run:

```powershell
gofmt -w cmd/createcode/serve_git_show_snapshot_test.go
go test -buildvcs=false ./cmd/createcode -run '^TestBackupClassifierFailureProbes$' -count=1 -timeout=180s
go test -buildvcs=false ./cmd/createcode -run '^$' -count=1 -timeout=180s
```

Formatting completed. Classifier probe PASS, exit 0, package time 2.334s.
Compile-only check PASS, exit 0, package time 1.722s, `[no tests to run]`.
Neither command executes the new Git regression. No fresh Git-dependent PASS or
reproduced leak is claimed.

Host/controller next step (outside this role sandbox):

```powershell
go test -buildvcs=false ./cmd/createcode -run '^TestGitShowAuthorizationSnapshot$' -count=1 -v -timeout=240s
```

Inspect any failure to distinguish fixture/injection errors from actual 200
content disclosure. Only after reproducing the leak should a minimal fix bind
backup diff inspection to Show's returned immutable revision and captured root.
Then rerun this regression plus the existing backup diff/classifier tests.
Source inspection suggests the current handler re-resolves the original query
revision, but that is not runtime evidence. Root mismatch, concurrent worktree
changes, external Git configuration, staged-only diffs and browser/native flows
remain outside this regression. No race/full-suite/vet/build/hosted CI checks
were performed. All prior changes, operational STATE/EVENTS and release blockers
remain untouched. No S19–S22 work, credentials, real data, paid APIs, commits,
pushes, merges, releases, unrelated PR actions or product acceptance claims.

## Host execution and minimal fix (2026-10-20)

The host/controller ran the disposable regression before changing production code:

```powershell
go test -buildvcs=false ./cmd/createcode -run '^TestGitShowAuthorizationSnapshot$' -count=1 -v -timeout=300s
```

Expected-security regression reproduced on both root and single-parent commit
shapes: a non-admin received HTTP 200 and the synthetic backup marker/SQLite
header. The first merge fixture was invalid for this test because the default
merge `git show` output had no marker; the fixture now uses a distinct second
parent tree and treats the merge patch as opaque while keeping direct
`DiffContains` protected/unrelated controls. The revised test injects the ref
move synchronously at the `authorizeBackupDiff` boundary, after `Show` has
captured commit A. No sleeps or racing goroutines are used.

The minimal fix passes `gitRoot(r)` and `result["revision"]` to
`authorizeBackupDiff`, binding inspection to the same canonical repository and
immutable commit returned by `Show`. It does not change authorization policy.

Post-fix focused verification:

```powershell
go test -buildvcs=false ./cmd/createcode -run '^TestGitShowAuthorizationSnapshot$' -count=1 -v -timeout=300s
```

PASS, exit 0; root, single-parent and merge fixtures passed. Protected
non-admin requests are denied before protected fixture bytes are written;
admins and ordinary-content controls receive the captured A revision. The test
also verifies the disposable artifacts remain unchanged.

The first revised fixture run failed on its invalid merge-marker assertion;
this was a test-setup failure, not a production result. After correcting the
fixture, all three commit-shape subtests passed. Windows Wails, bearer middleware,
workspace ownership, concurrent worktree writes, hosted CI, and product
acceptance remain unverified. No commit, push, merge, release or PR action was
taken.

## Follow-up after independent review (2026-10-20)

The first independent review identified that the handler evaluated `gitRoot(r)`
separately for display and authorization, leaving repository-root consistency
unproven. The handler now captures the canonical root once and reuses it for
both `gitops.Show` and `authorizeBackupDiff`. This is a consistency hardening;
the pre-fix ref-movement disclosure was already reproduced independently.

After this follow-up, the host/controller reran:

```powershell
go test -buildvcs=false ./cmd/createcode -run '^(TestGitShowAuthorizationSnapshot|TestDatabaseBackupGitDiffAuthorization|TestBackupIndeterminateDiffBoundary|TestBackupClassifierFailureProbes)$' -count=1 -timeout=300s
```

PASS, exit 0; package time 40.918s. This includes the disposable root,
single-parent and merge snapshot regression and the related backup diff,
indeterminate-diff and classifier tests. The isolated role's earlier permission
denials remain accurate for that environment and were not recast as host test
failures. The updated root capture is verified by source inspection and the
same regression run; no symlink/root-replacement injection test was added.

Independent approval is still pending. No full repository suite, race, vet,
build, browser/native, hosted CI or product acceptance is claimed.

Director harness regression check after the follow-up: `pwsh -NoProfile -File scripts/autonomy/director.test.ps1` PASS, exit 0. It covers state transitions, authentication preflight, separate role contexts, and journal/restart recovery; it is harness validation, not product acceptance.

Final latest-source verification (2026-10-20): after the bare top-level directory-reference correction, the host reran `pwsh -NoProfile -File scripts/autonomy/director.test.ps1`; PASS, exit 0. This validates the current scoped-snapshot harness revision, including its scope regressions. The Director stopped because its independent decision found no safe, nonduplicative next task in this restricted context. No product acceptance or release decision follows from this harness pass.
