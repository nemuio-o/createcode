# Independent backup-content authorization verification

Task: `verify-backup-content-authz-20261020`.

Developer disposition: no reproducible product regression found in this review;
end-to-end verification is blocked by this process's sandbox. Independent
Reviewer approval and Director adjudication remain pending. Historical successful
runs in the earlier audit are not fresh results from this task.

Read repository/ancestor instruction locations (no AGENTS.md found), current
STATE/ROADMAP, existing backup audit, actual changed handlers, ownership guard,
SQLite classifier, Git blob inspection, and associated tests. No interrupted
task was replayed. This document is the only retained change from this task.
An exploratory default-revision assertion was removed after source inspection
showed `resolveRevision` rejects an empty revision before returning content;
the exploratory test run failed earlier at Git setup and proves no regression.

## Source findings

- `cmd/createcode/serve.go`: authorization/scope middleware precedes idempotency;
  backup and migration admin gates precede ledger claim/replay. Filesystem,
  attachment rendering, template body and changelog reads classify content
  before responding/parsing. Working diffs inspect old/new blobs. External
  GitHub diff/review-prompt routes require admin before invoking GitHub.
- `cmd/createcode/serve_lifecycle.go`: backup creation requires admin; release
  changelogs are checked before parsing.
- `cmd/createcode/serve_git.go`: committed file content is checked and commit
  diffs receive additional complete-blob inspection.
- `cmd/createcode/workspace_authorization.go`: authenticated non-admin backup
  reads are denied; admin scopes and tokenless local mode bypass this content
  restriction. Temporary workspace access separately checks owning session,
  assigned root and subject. An admin scope is not a blanket bypass of that
  separate ownership guard. Ordinary workspaces remain shared.
- `internal/session/export.go`: VACUUM INTO copies the full database; detection
  deserializes SQLite bytes and checks required CreateCode columns in three
  tables. It is structural classification, not provenance or encryption.
- `internal/gitops/gitops.go`: checks changed index/worktree or parent/commit
  blobs, including deletions, root commits and multiple parents.
- Tests inspected: `cmd/createcode/serve_backup_authz_test.go`,
  `cmd/createcode/serve_updates_test.go`, `internal/session/export_test.go`, plus
  existing endpoint and temporary-workspace ownership tests.

## Fresh commands and results

```powershell
go test ./internal/session -run '^(TestIsDatabaseBackupContent|TestBackupAndVerify|TestTemporaryWorkspaceOwnerMatchesPathAliases|TestTemporaryWorkspaceOwnerRecognizesOnlyResolvedDescendants)$' -count=1 -v -timeout=180s
```

PASS, exit 0, package 3.757s. All four named tests passed. Inside/outside
junction cases logged skips because junction creation returned Access denied.

```powershell
go test ./cmd/createcode -run '^(TestBackupAuthorizationBoundary|TestDatabaseBackupGitDiffAuthorization|TestUpdatesAndReleasesRejectDatabaseBackupContent|TestBackupEndpoint|TestBackupVerifyEndpoint|TestMigrationEndpoints|TestFSEndpoint|TestAttachmentsEndpoint|TestTemplateWorkspaceAuthorization|TestTemporaryWorkspaceAPIsRequireSessionAndSubjectOwnership)$' -count=1 -v -timeout=240s
```

FAIL, exit 1, package 6.991s. HTTP probes could not connect to their loopback
httptest listeners: connectex reported socket access forbidden by permissions.
The Git diff test failed at `git init` because writing disposable `.git/config`
was denied. No authorization response assertion completed successfully in this
run; these failures do not establish a product regression.

```powershell
go test ./internal/gitops -count=1 -timeout=180s
go test ./cmd/createcode -run '^TestDatabaseBackupGitDiffAuthorization$' -count=1 -v -timeout=180s
```

Both FAIL, exit 1, packages 4.067s and 3.671s respectively. All Git package
tests failed during disposable Git setup with `.git/config: Permission denied`.
The separate HTTP Git test failed at the same setup step.

`git diff --check`: PASS, exit 0; LF/CRLF conversion warnings only. No race,
full-suite, vet, hosted CI, browser or packaged Wails run was performed here.

## Limits and handoff

Rerun the focused HTTP/Git matrix in an authorized environment supporting
loopback and disposable Git repositories before claiming fresh end-to-end
verification. No sandbox elevation is available in this task.

Classifier limits remain: malformed/unreadable SQLite or inspection errors
return false, and schema changes or transformed database content are outside
the demonstrated exact-backup cases. Matching unrelated schemas can be denied.
These are review considerations, not newly reproduced exploits. Concurrent
workspace/Git changes between inspection and response are not tested here.

All pre-existing dirty files, credentials, data, release blockers and Director
state are preserved. No commit, push, PR action, merge or release occurred.
The Developer does not approve its own task or start the next roadmap cycle;
the Director owns selection of one safe S0-S18 task after Reviewer approval and
the recorded account/safety gates.

## Host-side verification after the sandbox hold

The actual Director run was correctly held: its MXC role sandboxes could not
read the linked worktree's Git metadata or access local HTTP listeners. To
avoid weakening the sandbox, the controller ran the same focused checks from
the desktop's isolated local workspace environment. This is separate evidence,
not evidence that those tests ran inside MXC.

```powershell
go test ./cmd/createcode -run '^(TestBackupAuthorizationBoundary|TestDatabaseBackupGitDiffAuthorization|TestUpdatesAndReleasesRejectDatabaseBackupContent|TestBackupEndpoint|TestBackupVerifyEndpoint|TestMigrationEndpoints|TestFSEndpoint|TestAttachmentsEndpoint|TestTemplateWorkspaceAuthorization|TestTemporaryWorkspaceAPIsRequireSessionAndSubjectOwnership)$' -count=1 -v -timeout=240s
```

PASS, exit 0, package 13.685s. All ten selected tests passed, including the
backup-content checks for `/updates` and `/releases`, the Git diff boundary,
and temporary-workspace ownership API checks. Windows symlink coverage was
skipped because the current user lacks the required symlink privilege.

```powershell
go test ./internal/gitops -count=1 -timeout=180s
```

PASS, exit 0, package 23.415s.

The attempted `--add-dir` workaround did not make Git worktree discovery reliable
for read-only roles, so it was removed. Instead, the host orchestrator captures
status and diff summary for Developer and Director, then passes status plus
staged/unstaged patches to the Reviewer as untrusted repository data. Volatile
`STATE.json` and `EVENTS.jsonl` patches are omitted to limit context; their
paths remain visible in status. The prompts tell roles not to run Git commands
inside MXC. An isolated linked-worktree fixture verifies the Reviewer receives
the host-generated modified-file status and actual patch while Developer and
Director receive the status summary. The full
`pwsh -NoProfile -File scripts/autonomy/director.test.ps1` suite passed after
this change. Developer remains `workspace-write`; Reviewer and Director remain
`read-only`. No full-access mode was used. A fresh real role cycle must still
confirm this evidence path. Local HTTP tests remain controller-run because
one-shot MXC blocks networking. The prior Reviewer hold remains in force until
a new independent review and Director decision complete.
