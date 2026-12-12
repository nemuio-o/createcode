# Git show immutable revision and captured root re-review

Task: `rereview-git-show-immutable-root-20261020`.

Developer inspection found no concrete defect in the scoped correction. No
production code or regression tests were changed. Independent review remains
unobtained: two reviewer-agent launch attempts failed before a reviewer ran,
with `failed to load model context` / `invalid thread-store request: no rollout
found`. This report is not independent approval or product acceptance.

## Inspection and evidence

Read both requested evidence documents and inspected:

- `cmd/createcode/serve_git.go`, especially lines 103–126;
- `cmd/createcode/workspace_authorization.go`, especially lines 459–484;
- `internal/gitops/gitops.go`, especially lines 294–320 and 439–536;
- `cmd/createcode/serve_git_show_snapshot_test.go` in full.

No AGENTS.md was found in the repository hidden-file search or at the checked
drive/project ancestor locations. The supplied host Git snapshot is the
pre-existing-change baseline; no Git commands were run.

The handler captures `root := gitRoot(r)` once, supplies it to Show, and reuses
it with `result["revision"]` for diff authorization. Show resolves the supplied
revision to a commit before reading either content or diff and returns that
same hash. DiffContains resolves the returned hash rather than the mutable
request ref. Thus display and inspection use one captured root string and
commit identity under the bounded stable-repository assumptions.

Both content classification and diff authorization precede writeJSON. For
authenticated non-admins, recognized or indeterminate backup blobs deny with
403; diff inspection errors deny with a generic 500 without returning the
captured patch. Existing admin and unauthenticated policy is retained. This
inspection does not establish bearer middleware or workspace ownership.

DiffContains retains root-commit enumeration, single-parent comparisons, and
comparison against every merge parent. It reads applicable old and target
blobs, including additions and deletions, rather than relying on patch text.
The snapshot test retains all three commit shapes, stable protected-A and
unrelated-B controls, ordinary-A controls, required synchronous A-to-B movement,
reader denial without protected bytes, captured-A admin responses, and unchanged
artifact checks. Merge patch marker assertions are intentionally omitted;
merge blob-classification and authorization controls remain. The injection is
stack-sensitive and explicitly fails if the move does not occur.

The probe document attributes a pre-fix root/single-parent disclosure and the
post-root-capture focused suite PASS (40.918s) to the host/controller. These are
historical attributed results, not reproduced here. The earlier review's
two-root-call observation is superseded by its host follow-up and current code.
The supplied snapshot has no content hashes, so identity between current bytes
and host-tested bytes cannot be independently established.

## Checks actually run in this role

```powershell
go test -buildvcs=false ./cmd/createcode -run '^TestBackupClassifierFailureProbes$' -count=1 -timeout=180s
```

PASS, exit 0, package time 6.704s. This checks classifier/authorization controls
using synthetic SQLite fixtures; it does not execute the Git snapshot test.

```powershell
go test -buildvcs=false ./cmd/createcode -run '^$' -count=1 -timeout=180s
```

PASS, exit 0, package time 1.711s, `[no tests to run]`. Compile-only validation
includes the snapshot regression but executes none of its assertions.

No Git-dependent tests, host-only harness, Git commands, full suite, race, vet,
build, native/browser or hosted CI checks were run in this role.

## Preservation and remaining limits

Only this new report was written. All pre-existing code, tests, evidence,
operational STATE/EVENTS, unrelated changes and release blockers were preserved.
No implementation was repeated or reverted. No roadmap work, credentials,
destructive user-data actions, commits, pushes, PR updates, merges or releases
were performed.

A captured pathname is not an open repository identity: concurrent repository
or symlink replacement remains outside the demonstrated boundary. No root
replacement injection test exists. External Git configuration, concurrent
worktree mutation, middleware/ownership, Windows native acceptance and other
release blockers remain unverified. The host/controller still needs an
independent reviewer disposition; the failed reviewer launches cannot serve as
approval.
