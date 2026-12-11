# API workspace authorization evidence reconciliation

Task: `audit-authz-evidence-freshness-20261019`, 2026-10-19.

Disposition: the P0 API authorization acceptance boundary remains open. Existing
evidence is substantially broader than the early Cycle 3 roadmap limitation;
that limitation must not be read as a current list of unprotected routes. This
document adds evidence only. It changes no product, tests, policy, acceptance
ledger, autonomy state, or release status.

Baseline: HEAD `b20df778e4565e5f66d5ad742d9c3509afe233cf`, Windows/amd64,
Go 1.27.0, with the pre-existing dirty/untracked authorization changes. Results
apply to that working tree, not clean HEAD. No AGENTS.md was found by repository
file discovery or direct checks of the workspace and its ancestors through C:\.
Existing changes, including autonomy records and scripts, were preserved.

## Current covered boundary

Source inspected: route registration in `cmd/createcode/serve.go`,
`serve_lifecycle.go`, and `serve_monitor.go`; scope middleware; and
`workspace_authorization.go`. The current contract protects recorded temporary
workspace/session ownership. Ordinary sessions remain shared under
`apiSubjectOwnsTemporarySession`; scope permission alone is not proof of
temporary-session ownership. Unauthenticated local mode and legacy owner rules
remain existing policy, not newly accepted isolation guarantees.

The following is an evidence grouping, not a claim that every method, parameter,
failure case, or owner-success path has an independent adversarial test. The
existing `TestTemporaryWorkspaceAPIsRequireSessionAndSubjectOwnership` was read
before selecting a candidate and rerun successfully in this task.

| Route group (all paths under `/api/v1`) | Current concrete test evidence |
| --- | --- |
| `fs`, `fs/tree`, `changes`, `diff`, `git/status`, `git/branches`, `git/history`, `git/show` | Foreign reads denied; missing/wrong session checks; denied file PUT preserves marker; owner Git status succeeds. `git/action` includes owner execution and foreign cached-response denial. This is not independent coverage of all Git mutations. |
| `prompt`, `terminals`, `terminals/{id}`, terminal `input`, `resize`, `input-status/{key}` | Foreign creation/control/list/detail checks and owner-created fixture terminal; no claim of browser Shell acceptance. |
| `sessions`, `sessions/{id}`, `sessions/{id}/messages`, `sessions/{id}/export`, `session?id=`, archived sessions and trash | Private session visibility, direct-read denial, organization mutation denial, owner list and session-create cached-result ownership checks. Shared ordinary-session behavior is preserved. |
| `runs`, run detail/intents/cancel/stop, `jobs`, `queue`, queue cancel/run, `approvals` and approval item/decision | Filtered lists, private record/control denial, pending approval preservation and selected cached decision/cancel checks; global queue execution requires admin. |
| `events/history`, live `events` SSE, `audit`, `logs` | Private scoped/history/global visibility checks, including SSE; isolated HTTP boundary only. |
| `search`, `attachments/render`, `setup`, `preview` | Foreign private-message/cursor filtering, private file-render denial, setup/preview metadata denial and owner controls. These supersede the earlier missing-search/setup evidence. |
| `notifications`, notification read/delete/read-all, `errors`, `recovery`, `admin/summary`, `reconcile` | Private record filtering/control checks and admin-only global operations, including selected cached notification response checks. |

Sources for this reconciliation are the actual test above, ROADMAP Cycle 3 and
later API-boundary/Cycle 6–7 records, and SURFACE_AUDIT's cross-cutting blockers.
The latter two documents contain historical test results, not new test runs by
this task. In particular, the early statement that session listing and existing
Shell controls are outside the guard is superseded by the current test/source.

## Completed work excluded from new candidates

Read the completed reports and corresponding test definitions. These families
are accounted for, not reopened or inventoried again:

| Family | Existing evidence files under `docs/` and current test |
| --- | --- |
| Worktree item deletion and collection | ROADMAP deletion evidence; `audit-worktree-collection-authz-20261019.md`; `TestTemporaryWorkspaceWorktreeDeletionRequiresOwner`, `TestWorktreeCollectionAuthorization` |
| Isolate | `audit-isolate-workspace-authz-20261019.md`; `TestIsolateWorkspaceAuthorization` |
| Windows path aliases | `audit-authz-path-aliases-20261019.md`; `TestTemporaryWorkspacePathAliasAuthorization` |
| Workflow | `audit-workflow-workspace-authz-20261019.md`, `audit-workflow-replay-cwd-authz-20261019.md`, `audit-workflow-cwd-capture-consistency-20261019.md`; corresponding workspace/replay/capture tests |
| Template | `audit-template-workspace-authz-20261019.md`; `TestTemplateWorkspaceAuthorization` |
| Trigger reads, mutations and cached POST | `audit-trigger-read-workspace-authz-20261019.md`, `audit-trigger-mutation-workspace-authz-20261019.md`, `audit-trigger-post-replay-authz-20261019.md`; corresponding three authorization tests |
| Schedule | Main two-subject test already exercises list/create/detail/trigger/cancel, legacy fixture records and selected replay denials; ROADMAP records its completed boundary evidence. No new schedule audit is proposed. |

Those reports record focused passing checks (some also race runs); they are
historical here and were not rerun. Later workflow capture/replay and trigger
mutation/replay reports supersede the narrower exclusions in their earlier
reports. `validate-authz-root-regressions-20261019.md` records full root
test/vet/build success at this HEAD with its then-current dirty tree. It predates
some later audit changes and is not fresh full-suite evidence for today's tree.
Neither interrupted POST-replay inventory task was resumed.

## Concrete remaining evidence gaps

1. **Candidate: GET `/api/v1/export`.** `registerLifecycleRoutes` binds
   `handleExportAll` without `sessionOwnerGuard`. `scopeForRequest` assigns GET
   `read`; `handleExportAll` calls `s.st.ExportAll` without a subject predicate
   or `requireAdmin`. `internal/session/export.go:ExportAll` counts and selects
   all sessions before exporting their contents. This is a source-backed
   disclosure candidate under the current temporary-session privacy contract,
   not a newly demonstrated runtime bypass.
   Existing `TestBulkExportImport`,
   `TestBulkExportPagesIncludeArchivedAndTrashedSessions`,
   `TestBulkExportRequiresSnapshotForContinuation`, and
   `TestBulkExportRejectsContinuationAfterSessionMutation` were inspected. They
   cover portable data, archive/trash inclusion, paging and revision consistency
   using unauthenticated fixtures, not two authenticated subjects owning private
   temporary sessions. Searching all `cmd/createcode/*test.go` references to
   `/api/v1/export` and `handleExportAll` located these lifecycle tests; the
   main authorization test covers per-session export, not bulk export.
2. **Guarded session subroutes lack equivalent direct two-subject evidence.**
   Registration already wraps message edit (`messages/{seq}`), `usage`,
   `workspace-association`, `verify`, session `changes`, `checkpoints`, `revert`,
   comment item/respond and session `logs` with `sessionOwnerGuard`. The main
   two-subject test does not directly exercise these route shapes. Existing
   session/workspace-association, logs/usage/storage and scope tests provide
   functional/capability evidence; they must not be called absent tests or
   demonstrated authorization vulnerabilities. Remaining evidence is route-level
   foreign denial plus owner functionality, especially before side effects.

This bounded review does not certify every remaining API route. Ordinary-session
sharing semantics, legacy ownership exceptions and other release blockers remain
open. No global POST replay inventory or product redesign is included.

## One disposable two-subject reproduction plan (not executed)

Target only GET `/api/v1/export`; use an isolated test file in a future authorized
task, reusing `newTestServer`, `httptest.NewServer(s.handler())`, and temporary
workspace setup from the existing authorization test. No real server, model,
watcher, credentials, home directory or external service is needed.

1. Enable authentication with an invented fixture server token. Seed distinct
   subjects A and B with synthetic `read write` tokens, neither admin. Through
   HTTP create a temporary session for each using different creation keys. Add
   distinct private message/title markers through the fixture store; create one
   ordinary shared control session. Record IDs/CWDs without printing bodies.
2. Confirm A can GET its own `/sessions/{A}/export`, while B receives 404 and no
   A marker. Confirm missing/invalid tokens receive 401. This establishes that
   the fixture actually activates the intended boundary.
3. As B, GET `/export?limit=1000`. Decode the JSON and check every item's session
   ID, CWD, title and messages for A's values. Repeat as A against B's values.
   Source predicts private content may be present; record actual status and
   assertions before calling it reproduced. Acceptance requires foreign private
   contents absent or an explicit capability denial, while authorized export
   and ordinary shared controls remain usable.
4. Repeat with `limit=1`, following returned `nextOffset` and `snapshot` until
   complete, without mutations between pages. Assert foreign contents never
   appear on any page and evaluate `total`/offset metadata for private-session
   count leakage. Use each subject's own first-page snapshot. Keep existing
   continuation/revision tests as controls; do not prescribe filtering after
   pagination, which could skip records or leak counts.
5. Compare fixture session/message counts and marker contents before/after all
   GETs. Stop after documenting results. Do not fix product code, import the
   bundle, purge anything, run GitHub/model commands, or expand to POST replay.
   Test-managed temporary fixtures provide cleanup.

## Checks actually run for this task

`go test ./cmd/createcode -run '^(TestTemporaryWorkspaceAPIsRequireSessionAndSubjectOwnership|TestScopeEnforcement|TestBulkExportImport|TestBulkExportPagesIncludeArchivedAndTrashedSessions|TestBulkExportRequiresSnapshotForContinuation|TestBulkExportRejectsContinuationAfterSessionMutation)$' -count=1 -timeout=120s`

PASS, exit 0, package time 7.652s. All six named test functions exist; no new
test was added. This verifies existing coverage remains green, not the proposed
export privacy assertion. `git diff --check` and the new-file check
`git diff --no-index --check -- NUL docs/archive/audit-authz-evidence-freshness-20261019.md`
both exited 0 with line-ending warnings only. No full suite, race, frontend, browser or native run
was performed. The only task file is this document. Existing P0 and native,
filesystem/concurrency, UI and hosted-CI release blockers remain unchanged.
