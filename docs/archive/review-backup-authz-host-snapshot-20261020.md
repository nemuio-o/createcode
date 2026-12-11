# Backup-content authorization evidence review

Task: `review-backup-authz-host-snapshot-20261020`, 2026-10-20.

Developer disposition: no concrete defect reproduced; no product change warranted
by this review. Independent Reviewer approval and Director adjudication remain
pending. This report does not grant release or roadmap acceptance.

## Scope and repository evidence

Read ancestor/repository instruction locations; no AGENTS.md was found. Inspected
current STATE, ROADMAP, SURFACE_AUDIT, both backup audit/verification documents,
backup/migration and content-returning handlers, authorization middleware and
guards, SQLite classifier, Git blob inspection, and backup regression fixtures.

Used the harness-provided host status and diff summary as repository data. Every
listed modified/untracked file predates this task, including the two existing
backup reports and backup test file. The supplied snapshot contains file status
and aggregate diff statistics, not full patches or file hashes. Current source
was readable, but exact patch attribution and identity with the tested host
revision cannot be independently established from that summary alone. No Git
command was run in this role. This new report is the only file changed here.

## Source assessment

- The handler chain authenticates and checks method scopes before idempotency.
  Backup and migration apply require admin before ledger claim/replay; their
  handlers also check admin before creating a backup.
- `authorizeBackupRead` denies authenticated non-admin access to structurally
  recognized CreateCode SQLite backups. Filesystem reads, attachment rendering,
  template bodies, committed file content, and updates/releases parsing invoke
  the guard before returning or parsing protected content.
- Working and committed diffs additionally inspect complete changed blobs.
  `DiffContains` checks index/worktree or parent/commit sides, including deleted
  content, root commits and multiple parents. Inspection errors in the diff
  wrapper deny the response. GitHub diff/review-prompt routes require admin.
- Tokenless local mode and admin backup-content access remain intentional.
  Temporary-workspace ownership is a separate check; admin scope alone does not
  bypass a known foreign workspace owner.
- The regression fixtures cover non-admin backup/migration creation, backup
  replay denial, direct/render/template/Git reads, renamed artifacts, ordinary
  file controls, and admin/local access. Source inspection is distinct from
  executing those HTTP/Git assertions in this role.

## Evidence provenance and checks

Recorded host evidence below is taken from
`docs/archive/verify-backup-content-authz-20261020.md`, under "Host-side verification
after the sandbox hold". It was not executed by this role:

```powershell
go test ./cmd/createcode -run '^(TestBackupAuthorizationBoundary|TestDatabaseBackupGitDiffAuthorization|TestUpdatesAndReleasesRejectDatabaseBackupContent|TestBackupEndpoint|TestBackupVerifyEndpoint|TestMigrationEndpoints|TestFSEndpoint|TestAttachmentsEndpoint|TestTemplateWorkspaceAuthorization|TestTemporaryWorkspaceAPIsRequireSessionAndSubjectOwnership)$' -count=1 -v -timeout=240s
```

Recorded host PASS, exit 0, package 13.685s; ten selected tests passed. Windows
symlink coverage was skipped for missing privilege.

```powershell
go test ./internal/gitops -count=1 -timeout=180s
```

Recorded host PASS, exit 0, package 23.415s. The report also records a successful
host PowerShell Director harness suite; that is harness evidence, not proof of
a completed real Developer/Reviewer/Director continuation cycle.

The earlier verification document explicitly labels sandbox HTTP/Git runs as
FAIL due to loopback/disposable Git setup restrictions. Those failures are not
authorization passes or reproduced product defects. Its earlier session test
and Git whitespace-check results belong to that earlier task, not this one.
The older audit's original reproduction PASS means disclosure reproduced before
remediation; it is not evidence that the original boundary was acceptable.
These distinctions are accurate in the existing reports.

Fresh command executed by this sandbox role:

```powershell
go test -buildvcs=false ./internal/session -run '^(TestIsDatabaseBackupContent|TestBackupAndVerify)$' -count=1 -v -timeout=180s
```

PASS, exit 0, package 1.304s. `TestBackupAndVerify` passed (0.35s), and
`TestIsDatabaseBackupContent` passed (0.27s). These use disposable SQLite data;
they verify backup integrity/no-overwrite and content classification, not the
HTTP authorization boundary. VCS stamping was disabled to avoid Git discovery.
No loopback-dependent test, Git command, race suite, full suite, vet, build,
hosted CI, browser or packaged application check was run by this role.

## Limits and handoff

Classification is structural, not provenance or encryption. Invalid/unreadable
SQLite, deserialization/query errors, changed schemas and transformed content
are outside the demonstrated exact-backup boundary; the classifier returns
false on inspection errors. Matching unrelated schemas can be denied. Concurrent
workspace/Git changes between inspection and response remain untested. These
are retained limitations, not newly reproduced bypasses. Symlink coverage remains
skipped in the recorded host matrix. No raw host transcript or full host patch
was supplied in this role's prompt.

Preserved all pre-existing dirty changes, operational state/events, credentials,
user data and release blockers. No commit, push, merge, PR action, release,
external message or paid API call occurred. Windows Wails/DPAPI, ACL/DACL,
Shell delivery/replay, native acceptance, remaining API/session boundaries,
Git/editor failure matrices and hosted Actions blockers remain open as recorded
in SURFACE_AUDIT. The independent Reviewer must assess this evidence; only after
approval may the Director select a safe S0-S18 item under existing safety and
usage gates. This Developer role does not select or start that next task.
