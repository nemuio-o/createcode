# Backup addition/deletion boundary evidence handoff

Task: `verify-backup-add-delete-diff-boundary-20261020`.

Developer disposition: test-only extension prepared for independent review.
No product defect reproduced; no product fix or product acceptance claimed.

## Change boundary

No AGENTS.md found at repository/ancestor locations or through the hidden-file
repository search. The supplied host status is the pre-existing dirty baseline,
including the existing test being extended. No Git commands were run in this
role, including against disposable repositories. No operational STATE/EVENTS,
roadmap, release blockers, credentials or unrelated files were changed.

Changed `cmd/createcode/serve_backup_diff_indeterminate_test.go` only to extend
its existing matrix and unchanged-artifact assertions. This document is new.
The snapshot contains status and aggregate statistics, not original file blobs;
exact patch attribution and host-tested byte identity require host review.

## Reproduction specification

For each existing invalid-page, malformed-schema, and unrelated SQLite fixture,
add a disposable addition repository and a disposable deletion repository.
Addition starts with an attributes-only baseline commit and adds the fixture in
a second commit. Deletion starts with a tracked fixture, removes it for working
diff inspection, then commits the deletion. Both committed cases therefore have
one parent; neither is a root commit. No untracked working addition assertion is
made because the working diff API does not include untracked files.

The new cases specify nine diff configurations and 27 HTTP actor requests:
working deletion and committed addition/deletion for each of three fixtures.
Existing modified-file cases remain. Direct DiffContains checks precede HTTP
`/api/v1/diff` or `/api/v1/git/show?revision=HEAD` requests. Indeterminate fixtures
require owner/foreign-reader 403 without the private marker, SQLite header or
full fixture bytes; admin requires 200 with visible content. Unrelated SQLite
requires 200 with its ordinary marker for all actors. Forced text attributes
make disclosure observable. The owner owns the synthetic source session, not
the disposable Git workspace; this is content authorization evidence.

Read probes check that deleted artifacts remain absent, other artifacts remain
byte-identical, and attributes remain byte-identical after each actor batch.
These assertions concern worktree artifacts, not a complete repository or source
store immutability audit. All data and bearer tokens are synthetic; HTTP is
in-process without a listener. Git in the test is restricted to t.TempDir repos.

## Execution and independent review handoff

Formatting with gofmt completed. The initial scripted edit could not start the
local Python alias; the edit was applied with apply_patch instead. No Python
edit executed. The initial classifier-only command passed, exit 0, package
6.920s; it does not establish final edited test compilation or Git behavior.

No exposed host-authorized execution mechanism was found. This role cannot
invoke Git-dependent tests or initiate a competing Director/Reviewer cycle.
The existing host/controller should execute and preserve raw output for:

```powershell
go test -buildvcs=false ./cmd/createcode -run '^(TestBackupIndeterminateDiffBoundary|TestDatabaseBackupGitDiffAuthorization|TestBackupClassifierFailureProbes)$' -count=1 -v -timeout=240s
go test -buildvcs=false ./internal/gitops -count=1 -timeout=180s
```

Then submit these two files and the host diff/results to the separate Independent
Reviewer through the existing runner. No host result from the earlier modified-
file matrix establishes that these new cases passed. Reproduce failures before
considering a narrowly scoped product fix. Integration execution and independent
review remain pending, not implicitly approved by this handoff.

Remaining limits: staged-only changes, renames, root/merge commits, external diff
configuration, inspection/response races, alternate/transformed headers, and
browser/native flows. No full suite, race, vet, hosted CI or Wails checks run.
All existing release blockers remain open. No S19-S22 work, real user data, paid
APIs, commits, pushes, PR modifications, merges or releases were performed.

Final-source check actually run after applying and formatting the extension:

```powershell
go test -buildvcs=false ./cmd/createcode -run '^TestBackupClassifierFailureProbes$' -count=1 -v -timeout=180s
```

PASS, exit 0, package 2.181s; all classifier probe subtests passed. This compiled
the extended matrix but did not execute TestBackupIndeterminateDiffBoundary.
The Git-dependent additions/deletions remain unexecuted pending the host path.
