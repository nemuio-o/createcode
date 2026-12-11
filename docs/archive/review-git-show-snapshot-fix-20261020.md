# Git show snapshot fix review

Task: `review-git-show-snapshot-fix-20261020`.

Developer disposition: no concrete defect found in the mutable-ref correction;
no production or regression-test changes made. Fresh runtime verification of
the snapshot boundary is blocked by sandbox permissions. Independent Reviewer
and Director adjudication remain pending; this is not product acceptance.

## Inspection

No AGENTS.md was found by the hidden-file repository search or at checked
ancestor and source-directory locations. Inspected `serve_git.go`,
`workspace_authorization.go`, Gitops Show/DiffContains, the untracked snapshot
regression and evidence report, related backup regressions, ROADMAP,
SURFACE_AUDIT, and earlier host-review evidence.

Show resolves a commit before capturing its response and returns that hash as
`revision`. The handler now passes this returned revision to authorizeBackupDiff
instead of the mutable query revision. DiffContains resolves that hash and
checks changed parent/target blobs, including root and merge branches. The
guard denies recognized/indeterminate backups for authenticated non-admins and
fails closed with a generic error on inspection failure, before writeJSON.

The regression moves a disposable branch from captured A to unrelated B
synchronously at the authorizeBackupDiff auth lookup. It requires the move to
have occurred, stable blob-classification controls, protected-reader denial
without fixture bytes, admin/ordinary captured-A responses, and unchanged
artifact bytes. Root, single-parent, and merge fixtures are present. The merge
patch is intentionally opaque: marker assertions are omitted for merge output;
its blob controls and authorization assertions still apply. The stack-sensitive
injection fails explicitly if a refactor prevents the move. This direct-handler
test does not establish bearer middleware or workspace ownership behavior.

The existing evidence document's host execution section reports a pre-fix
root/single-parent disclosure and a post-fix three-shape pass. Those remain
attributed historical host results, not results reproduced here. The original
reproduction was not replayed and production was not reverted. The document's
earlier pending-fix prose describes the earlier stage, superseded by that host
section. Its root-binding description needs a narrow reading: the current
handler calls gitRoot(r) twice; it does not retain one root snapshot. Concurrent
repository/root replacement remains outside this review's demonstrated boundary.
No root-race exploit or new production defect is claimed.

## Checks actually run

```powershell
go test -buildvcs=false ./cmd/createcode -run '^(TestGitShowAuthorizationSnapshot|TestBackupAuthorizationBoundary|TestDatabaseBackupGitDiffAuthorization|TestBackupIndeterminateDiffBoundary|TestBackupClassifierFailureProbes)$' -count=1 -v -timeout=300s
```

FAIL, exit 1, package time 8.834s:

- TestGitShowAuthorizationSnapshot: all three shapes failed at disposable Git
  init, unable to write `.git/config` (permission denied). No snapshot assertion
  was reached.
- TestDatabaseBackupGitDiffAuthorization: disposable Git init failed with the
  same permission error.
- TestBackupIndeterminateDiffBoundary: all twelve fixture/side subtests failed
  at disposable Git init, before diff authorization checks.
- TestBackupAuthorizationBoundary: first session-creation HTTP request failed
  connecting to loopback with a socket access-permissions error.
- TestBackupClassifierFailureProbes: PASS, 1.02s, including unrelated SQLite,
  added/uppercase columns, missing operation table, invalid view/page size and
  owner/admin controls. This individual pass does not make the command pass.

```powershell
go test -buildvcs=false ./internal/session -run '^(TestIsDatabaseBackupContent|TestBackupAndVerify)$' -count=1 -v -timeout=180s
```

PASS, exit 0, package time 1.299s. TestBackupAndVerify passed (0.35s);
TestIsDatabaseBackupContent passed (0.25s). These verify disposable SQLite
integrity/no-overwrite and classification, not the Git snapshot HTTP boundary.

No Git command was invoked directly or against the linked worktree; the
requested regression commands attempted Git internally only in t.TempDir
repositories. VCS stamping was disabled. No permission escalation, sandbox
workaround, broad suite, race suite, vet, build, browser, Wails or hosted CI
verification was attempted. A host rerun of the first command is still required
for fresh runtime evidence; the sandbox setup failures are neither a reproduced
authorization bypass nor a passing security check.

## Preservation and Director handoff

This report is the only file added or edited by this task. All files in the
host dirty/untracked snapshot predate this review and were preserved, including
the fix, regression/evidence, operational STATE/EVENTS, and unrelated work. The
host summary provides status/statistics rather than full patches or hashes, so
exact patch attribution and identity with earlier host-tested bytes cannot be
established. No worktree Git checks were run.

The active runner owns independent Reviewer and Director calls. This Developer
does not self-approve, start a competing cycle, or select a next task. If the
independent review is approved, Director may select one safe roadmap task. A
bounded evidence candidate is inspection of repository-root capture consistency
across Git show and backup authorization, with any Git-dependent execution
reserved for an authorized host. This is a candidate, not started work.

Windows Wails/DPAPI, ACL/DACL, native/browser acceptance, hosted CI, concurrent
worktree/root mutation, external Git configuration, and all other release
blockers remain open. No credentials, paid API calls, commits, pushes, PR
modifications, merges, releases, or product acceptance claims were made.

## Host/controller follow-up

After this report was generated, the host reproduced the pre-fix leak, applied
and tested the minimal fix, and recorded the results in
`docs/archive/probe-git-show-authorization-snapshot-20261020.md`. The handler now
captures `gitRoot(r)` once and reuses that value for Show and backup diff
authorization, resolving the root inconsistency noted above. The focused host
suite passed after this follow-up. The remaining limit is the absence of a
symlink/root-replacement injection test; no root-replacement exploit is claimed.
The earlier sandbox-denied test results describe only this role's MXC
execution and remain preserved as such.
