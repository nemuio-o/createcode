# Backup workspace authorization audit

Task: `audit-backup-workspace-authz-commandcode-v2-20261020`, 2026-10-20.

**Disposition:** confirmed cross-subject disclosure under the current
owner-only temporary-session contract. Treat it as a critical/P0 candidate
pending the repository's severity rubric and deployment-exposure assessment.
An authenticated non-admin subject with
`write` scope can create a full SQLite backup, and an authenticated subject with
`read` scope can retrieve that backup through existing workspace read paths.
The backup contains another subject's temporary-session ID, title, message, and
workspace path. Backup creation alone was not treated as disclosure: the chain
requires a successful read of the backup bytes. No product behavior was changed.

**Remediation update (`fix-backup-authz-boundary-20261020`):** the original
backup-creation and content-read gaps were fixed in the working tree. Follow-up
review found additional `migrate/apply` creation and template-body read paths;
both are now covered by the same admin/content policy. Admin and tokenless
full-local behavior remain available. The original reproduction evidence is
retained; the current regression matrix and verification results are recorded
under "Remediation status" below.

## Baseline and scope

Baseline: branch `autonomy/createcode-release-readiness`, HEAD
`b20df778e4565e5f66d5ad742d9c3509afe233cf`, Windows/amd64, Go 1.27.0, with the
pre-existing dirty/untracked authorization changes preserved. Results apply to
this working tree, not clean HEAD or a deployed service. Repository discovery
and direct checks through the workspace ancestors found no `AGENTS.md`.

The existing evidence was inspected before writing the test. No prior backup
authorization audit was present. The completed bulk-export audit
(`docs/archive/reproduce-bulk-export-authz-20261019.md`) was read but not rerun; this
task uses one foreign per-session export as a control rather than repeating the
bulk-export work. No real user data, credentials, restore/import, merge,
release, or S19-S22 work was performed.

## Source-backed chain

1. `POST /api/v1/backup` is registered without `requireAdmin` at
   `cmd/createcode/serve_lifecycle.go:44`. `handleBackup`
   (`cmd/createcode/serve_lifecycle.go:1084`) requires an idempotency key and a
   relative `dest`, then calls `Store.Backup`; it has no subject or temporary
   workspace ownership check.
2. `Store.Backup` (`internal/session/export.go:410`) runs `VACUUM INTO` and
   copies the entire database. It is not a subject-scoped export.
3. Global middleware only enforces the method scope: `GET=read`, `POST=write`
   (`cmd/createcode/serve.go:861`). It does not enforce admin or session
   ownership for this route.
4. `GET /api/v1/fs` (`cmd/createcode/serve.go:3324`) resolves the process
   workspace and calls `requireWorkspaceSession` (`cmd/createcode/serve.go:3326`,
   `cmd/createcode/workspace_authorization.go:16`). A non-temporary process
   workspace is shared, so a subject with global `read` can retrieve the backup
   bytes.
5. `POST /api/v1/attachments/render` (`cmd/createcode/serve.go:2125`) loads
   paths under that same process workspace (`cmd/createcode/serve.go:2144-2151`)
   and embeds their bytes in the JSON response (`cmd/createcode/serve.go:2156`).
   It is a second content-returning path with the same shared-workspace
   behavior.

The intended owner-only boundary is visible in
`ExportAllForSubject` (`internal/session/export.go:70-100`), which filters
temporary sessions by `owner_subject`, and in the per-session ownership guard.
The backup and generic workspace-read paths bypass that boundary.

## Disposable fixture and observed matrix

Added `cmd/createcode/serve_backup_authz_test.go`, containing
`TestBackupTwoSubjectDisclosureReproduction`. It uses a test-managed SQLite
database, a disposable temporary workspace root, a loopback `httptest` server,
and invented bearer tokens. No real data or credentials are used.

Subjects and scopes:

- `owner`: `read write`; owns one temporary session.
- `other`: `read write`; owns a different temporary session and is the non-admin
  attacker/creator.
- `reader`: `read`; a separate non-admin subject using the read path.
- `backup-admin`: `read write admin`; administrative control.

Both temporary sessions have distinct IDs, CWDs, titles, messages, and workspace
marker files. The fixture also creates two `temporary_session_operations`
ownership rows.

| Probe | Observed result |
| --- | --- |
| Unauthenticated `POST /backup` | 401; no backup file created |
| `reader` (read-only) `POST /backup` | 403; no backup file created |
| `owner` backup and `GET /fs` | 201 then 200; owner and other subjects' fixture data are present |
| `other` backup and `GET /fs` | 201 then 200; foreign owner ID, title, and message are present |
| `reader` `GET /fs` of `other`'s backup | 200; the same foreign owner data is present |
| `other` `POST /attachments/render` of the backup | 200; foreign owner data is embedded in the JSON response |
| `other` direct `GET /sessions/{owner}/export` | 404; no owner CWD, title, or message markers |
| `backup-admin` backup and `GET /fs` | 201 then 200; both subjects' data are present |
| Full-local control | `VerifySQLite` passes; read-only SQL queries find both titles and messages; HTTP and local bytes are equal |

The two-session backup is verified with `session.VerifySQLite`; HTTP reads are
compared byte-for-byte with the on-disk backup. The non-admin `other` token
therefore performs both the unauthorized full-database copy and the successful
download. `reader` additionally demonstrates that a separate read-only subject
can access a backup once it exists.

## Source fixture preservation

Before any probe, the test records `Store.ExportAll` and the full set of
`temporary_session_operations` rows. After all backup/read operations it asserts:

- `ExportAll` is deeply equal, including both sessions and messages.
- Every `temporary_session_operations` ownership row is unchanged.
- Both disposable workspace marker files are unchanged.

An initial stricter test compared the source database file's SHA-256 hash and
failed after `VACUUM INTO`. Instrumentation showed the owner-backup case kept the
same file length and first differed at byte offset 27, the SQLite file-change
counter in the database header. The final test therefore claims logical fixture
preservation, not byte-identical source-DB preservation; it does not hide the
SQLite bookkeeping change. The backup contains the expected fixture rows. The
test does not measure the source database hash around every subsequent probe,
so it makes no claim about byte-level stability.

## Reproduction commands and results

From the repository root:

```powershell
go test ./cmd/createcode -run '^TestBackupTwoSubjectDisclosureReproduction$' -count=1 -v -timeout=120s
```

Final focused run: PASS, exit 0; test 0.44s, package 2.196s. The log records the
reproduced backup/read/attachment chain and logical source preservation.

```powershell
go test ./cmd/createcode -run '^(TestBackupTwoSubjectDisclosureReproduction|TestBackupEndpoint|TestBackupVerifyEndpoint|TestFSEndpoint)$' -count=1 -v -timeout=120s
```

PASS, exit 0, package 3.033s. All four named tests passed, including the existing
backup creation/overwrite controls and filesystem endpoint regressions.

```powershell
go test -race ./cmd/createcode -run '^TestBackupTwoSubjectDisclosureReproduction$' -count=1 -v -timeout=180s
```

PASS, exit 0; test 1.56s, package 4.277s. This is a targeted race run, not a full
race suite.

The original test intentionally asserted the observed disclosure, so the results
above meant **PASS means the vulnerability reproduced**, not that authorization
was acceptable. The remediation replaces that reproduction with the regression
matrix described below while preserving the original audit evidence here.

## Remediation status

Policy:

- `POST /api/v1/backup` now requires the `admin` scope in both the handler and
  the idempotency middleware. The middleware gate runs before claim/replay so a
  non-admin subject cannot replay an admin-created response with the same key.
- `POST /api/v1/migrate/apply`, like `POST /api/v1/backup`, requires admin scope
  in the handler and before idempotency claim/replay.
- Authenticated non-admin reads of backup content are rejected by a shared guard
  used by `GET /api/v1/fs`, `POST /api/v1/attachments/render`,
  `GET /api/v1/git/show`, `GET /api/v1/templates/{name}`, and
  `GET /api/v1/diff`. The changelog parsers also apply this guard before
  parsing bytes: `GET /api/v1/updates?path=...` and the fixed paths used by
  `GET /api/v1/releases`.
- The guard recognizes a SQLite database by deserializing it into an in-memory
  SQLite connection and checking required CreateCode table/column structure. It
  does not depend on a filename, prefix, extension, or path spelling, so renamed
  copies and aliases are classified the same way. This is structural detection,
  not a cryptographic identity check; unrelated databases with the same required
  schema can still be classified as backups.
- The open, tokenless server remains the trusted full-local mode and can still
  create, read, and render backups. A request carrying an admin API token also
  retains those operations.
- A consumer sweep found five API paths that can return workspace file content:
  `GET /api/v1/fs` (`w.Write`), `POST /api/v1/attachments/render`
  (`attach.Load` rendered into JSON), `GET /api/v1/git/show` (committed blob
  `content`/`diff`), `GET /api/v1/templates/{name}` (`tasktpl.Load` body), and
  `GET /api/v1/diff` (working-tree diff). The Git diff endpoints inspect the
  changed old/new blobs, so a text diff that embeds a database is denied even
  when its output begins with Git metadata. Changelog parsing is another
  content projection: `/updates?path=...` previously accepted an arbitrary path
  and `/releases` reads fixed changelog paths, so both now classify bytes before
  parsing. Other inspected reads require admin (`/memory`, `/terminal`), return generated/redacted support data
  (`/support`), return attachment metadata only (`/attachments`), parse a
  changelog (`/updates`, `/releases`), or perform local copy/restore writes
  (`handleRestore`/`copyFile`). `/export` returns session JSON and remains
  subject-filtered by the existing bulk-export remediation. No additional
  raw-byte response path was found in this sweep.
- `GET /api/v1/github/pr/diff` and `GET /api/v1/github/pr/review-prompt` return
  externally sourced GitHub diffs. These now require admin because the GitHub
  CLI diff does not provide complete old/new blobs for reliable content-based
  classification. Their non-admin denial is tested before invoking `gh`; no
  live GitHub request was made. GitHub PR fix prompts/comments were inspected;
  they do not include the PR diff body.

Changed files:

- `cmd/createcode/serve_lifecycle.go`: admin gate on backup creation.
- `cmd/createcode/serve.go`: idempotency admin gate and backup-content checks for
  migration apply, direct filesystem reads, attachment rendering, template
  bodies, changelog parsing, working diffs, and remote GitHub diff/prompt access.
- `cmd/createcode/serve_git.go`: backup-content checks for committed blob
  content and complete commit diffs returned by `git show`.
- `cmd/createcode/serve_lifecycle.go`: changelog backup-content check for
  release-note parsing.
- `cmd/createcode/serve_updates_test.go`: red/green regression for changelog
  parsing of a SQLite backup through both update endpoints.
- `internal/gitops/gitops.go`: changed old/new blob inspection for working-tree
  and commit diffs.
- `cmd/createcode/workspace_authorization.go`: shared non-admin read guard.
- `internal/session/export.go`: content/schema classifier for database backups.
- `cmd/createcode/serve_backup_authz_test.go`: end-to-end authorization matrix.
- `internal/session/export_test.go`: classifier unit coverage.

Remediated regression matrix (all assertions passed):

| Probe | Result |
| --- | --- |
| Unauthenticated `POST /backup` | 401; no file created |
| Reader, owner, and other non-admin `POST /backup` | 403; no file created |
| Non-admin `POST /migrate/apply` | 403; no `.pre-apply.bak` created |
| Admin `POST /migrate/apply` | 200; verified backup created before migration |
| Non-admin `POST /backup` with an admin's idempotency key/body | 403; existing backup unchanged |
| Non-admin `GET /fs`, attachment render, `git show`, and template body of admin backup | 403; no fixture markers in response |
| Admin `GET /templates/{name}` returning backup bytes | 200; fixture markers present |
| Non-admin working diff and whole-commit `git show` with forced-text SQLite backup | 403; admin receives both diffs |
| Non-admin ordinary text working diff | 200 |
| Non-admin `/updates?path=` SQLite changelog projection | 403; pre-fix test observed HTTP 200 with embedded marker |
| Non-admin `/releases` SQLite changelog projection | 403; admin retains 200 and parsed note |
| Non-admin GitHub PR diff and review prompt | 403 before any external GitHub command |
| Non-admin read/render of an out-of-band `Store.Backup` `*.data` artifact | 403 |
| Non-admin read/render of a renamed `nested/*.txt` copy | 403 |
| Non-admin read of a `./` path alias | 403 |
| Owner reading/rendering its own temporary workspace marker | 200; own marker returned, while backups remain denied |
| Admin `POST /backup`, `GET /fs`, attachment render, and `git show` | 201/200; both subjects' fixture data present |
| Tokenless local `POST /backup`, `GET /fs`, attachment render, and `git show` | 201/200; full-local behavior retained (all four operations exercised) |
| Ordinary text file and ordinary project SQLite file | 200 for non-admin read and render |
| Source fixture preservation | `ExportAll`, temporary-operation ownership rows, and workspace markers unchanged |

The symlink regression case is present, but `os.Symlink` was skipped on this
Windows host with `A required privilege is not held by the client`; the alias
read path is still covered by the content-based classifier and the alternate
path/name cases. No claim is made that the symlink assertion executed here.

Verification commands and exact results:

```powershell
go test ./cmd/createcode -run '^(TestBackupAuthorizationBoundary|TestBackupEndpoint|TestBackupVerifyEndpoint|TestFSEndpoint|TestAttachmentsEndpoint|TestScopeEnforcement|TestHostCommandEndpointsRequireAdmin|TestTemporaryWorkspaceAPIsRequireSessionAndSubjectOwnership|TestGitHTTPStateAndActiveTaskProtection)$' -count=1 -v -timeout=240s
```

PASS, exit 0; all nine tests passed, package 14.155s.

```powershell
go test ./cmd/createcode -run '^(TestBackupAuthorizationBoundary|TestMigrationEndpoints|TestTemplateWorkspaceAuthorization)$' -count=1 -v -timeout=240s
```

PASS, exit 0; all three tests passed, package 4.195s. The integrated boundary
test includes the new admin migration positive/negative cases and a renamed
backup served through a template body.

```powershell
go test ./internal/session -run '^(TestIsDatabaseBackupContent|TestBackupAndVerify|TestAPITokenSeedLookupRevoke|TestTemporarySessionOperationIsDurableAndBoundToInput|TestTemporaryWorkspaceOwnerMatchesPathAliases|TestTemporaryWorkspaceOwnerRecognizesOnlyResolvedDescendants)$' -count=1 -v -timeout=180s
```

PASS, exit 0; all six tests passed, package 3.782s.

```powershell
go test ./cmd/createcode ./internal/session -count=1 -timeout=300s
```

PASS, exit 0; `cmd/createcode` 78.387s, `internal/session` 19.031s.

```powershell
go test -race ./cmd/createcode -run '^TestBackupAuthorizationBoundary$' -count=1 -v -timeout=240s
```

PASS, exit 0; the boundary test passed under the race detector, package
6.758s. The symlink probe was skipped for the documented Windows privilege
limitation.

```powershell
go vet ./...
```

PASS, exit 0, no output.

```powershell
git diff --check
```

PASS, exit 0, no whitespace errors. Git emitted only pre-existing LF/CRLF
conversion warnings for modified text files.

### Fresh verification after Git diff and changelog coverage was added

The earlier broad package and race results above predate the final Git-diff and
changelog guards and must not be used as evidence for those additions. The
following commands were rerun against the current working tree:

```powershell
go test ./cmd/createcode ./internal/session -count=1 -timeout=300s
```

PASS, exit 0; `cmd/createcode` 127.486s and `internal/session` 20.368s.

```powershell
go test ./internal/gitops -count=1
```

PASS, exit 0; package 24.498s.

```powershell
go test -race ./cmd/createcode -run '^(TestDatabaseBackupGitDiffAuthorization|TestBackupAuthorizationBoundary|TestUpdatesAndReleasesRejectDatabaseBackupContent)$' -count=1 -v -timeout=300s
```

PASS, exit 0; all three tests passed under the race detector, package 14.266s.
The Windows symlink case in `TestBackupAuthorizationBoundary` was explicitly
skipped because creating a symlink returned `A required privilege is not held
by the client`.

The changelog regression was also run directly and passed with the existing
`TestUpdatesEndpoint` and `TestReleasesEndpoint` tests. Before the code change,
the new non-admin `/updates?path=` assertion failed with HTTP 200 and the
embedded marker; the assertion for `/releases` was present in that same test
but the first failure stopped that pre-fix run.

```powershell
go vet ./...
git diff --check
```

Both PASS, exit 0. `git diff --check` emitted only LF/CRLF conversion warnings.
No hosted GitHub Actions run or browser/UI verification was performed for this
backend authorization change.

No commit, push, merge, release, deployment, or production-exposure assessment
was performed.

## Severity, limits, and remaining risk

This is a critical/P0 candidate under the existing API workspace authorization
boundary because it crosses the owner-only temporary-session privacy contract
and exposes the entire database backup, not just a count or metadata. The
reproduction confirms the application-level boundary failure, but this audit
does not establish whether a production deployment is reachable or whether
real subject tokens and backup filenames are distributed. Confirmed priority
and incident response depend on that deployment assessment. The demonstrated
minimum conditions are an authenticated non-admin token with
`write` for creation, a non-temporary process working directory, and global
`read` for retrieval. The creator receives the relative destination and can read
it immediately; a separate read-only subject needs the filename or another way
to learn it. The test uses that observed path rather than assuming backup
creation alone was disclosure.

If an affected build is deployed, contain it by restricting backup creation to
administrators or disabling the endpoint, preventing non-admin workspace reads
of backup artifacts, and removing existing database backups from shared
workspaces. Review access logs before concluding that real-user data was
exposed or deciding on credential rotation or notifications; this synthetic
fixture demonstrates the code path, not a production incident.

Not established by this remediation: exposure of every non-session table,
behavior with other working-directory configurations, deployment/network
exposure, browser or Wails behavior, byte-for-byte source-DB preservation, or a
complete route inventory. Backup recognition is schema/content based rather than
cryptographic and is limited to CreateCode SQLite artifacts with the current
core tables; compressed, encrypted, heavily damaged, or deliberately rewritten
artifacts outside that shape are not classified. The tokenless local mode is
trusted by design, so direct OS or tokenless access is not a non-admin boundary.
No frontend, Windows-native, hosted-CI, or production run was performed. The
repository-wide `go vet ./...` check passed, but the regression execution was
limited to the two touched Go packages. Pre-existing authorization changes,
autonomy records, release blockers, and unrelated PRs remain untouched.
