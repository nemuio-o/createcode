# API runtime verification checkpoint — 2026-11-02

This checkpoint records a current package-wide API test run and the next coverage gap. It does **not** claim that every OpenAPI operation has been individually exercised.

## Inventory

`docs/openapi.json` declares 209 operations across 167 paths: 115 GET, 66 POST, 13 PUT, 3 PATCH, and 12 DELETE. `TestOpenAPISync` and `TestRouteTableMatchesRegistration` verify schema and route-registration consistency; those checks do not establish per-operation behavior.

## Run and correction

`go test ./cmd/createcode -json -count=1 -timeout=10m` passed on the current worktree in 398.066 seconds. The JSON event log recorded 726 passing test/subtest events and no failures.

The preceding full run exposed one incorrect test expectation in `TestBackupAuthorizationBoundary`: it treated a binary SQLite backup as a supported text attachment. The attachment renderer correctly rejects unsupported binary content with HTTP 400. The test now continues to verify direct backup read and Git authorization separately, renders an ordinary text fixture, and asserts that a tokenless binary attachment response does not disclose fixture data. The focused test and the subsequent full package run passed. On this Windows host, the optional symlink branch logs a skip when the required privilege is unavailable.

Other current checks:

- `go test ./internal/tool -count=1 -timeout=5m` — passed in 22.661 seconds, including the Windows regression where a timed-out shell's descendant retains an output pipe.
- `go test ./internal/agent -count=1 -timeout=5m` — passed in 6.820 seconds, including the tool-heavy conversation compaction behavior.
- `go vet ./internal/agent ./internal/tool` — passed.
- `npm run build` in `desktop/frontend` — TypeScript and Vite build passed.
- `git diff --check` — passed.

Follow-up verification after the session-history fix:

- `go test ./cmd/createcode -coverprofile=... -count=1 -timeout=10m` — passed in 395.191 seconds; package statement coverage was 58.7%. This is package-wide coverage, not proof that all 209 OpenAPI operations or their branches were exercised.
- `go tool cover -func` reported no functions at 0.0%, but this does not establish operation-by-operation completeness.
- The tool-heavy conversation regression was extended from 8 to 32 sequential tool calls, with the per-run step limit set to 40. It verifies compaction still occurs below the configured request-token threshold, all 32 tool results remain in new message history, and the assistant produces the final reply. `go test ./internal/agent -run '^TestCompactTokenBudgetDuringToolHeavyTurn$' -count=1 -timeout=180s` and `go test ./internal/agent -count=1 -timeout=5m` both passed.

## Cross-package defect found and fixed

The unfiltered `go test ./...` command cannot compile two scratch packages under `work/ui-home-20261023` because that directory contains multiple `main` declarations. Those files were left untouched. The 69 remaining root-module product packages were then tested while excluding `work/` and the already-passed `cmd/createcode` package. This run found one real failure in `internal/session`: without a compaction record, `HistoryAfterCompaction` reconstructed history through `Messages()`, which represented empty attachment slices as nil and differed under `reflect.DeepEqual` from `History()`'s empty slice.

`HistoryAfterCompaction` now returns `History()` directly when no compaction exists, matching its documented exact-history contract and avoiding duplicate reconstruction. After the change:

- `go test ./internal/session ./internal/agent -count=1 -timeout=5m` — passed (`internal/session` 56.557 s; `internal/agent` 6.561 s).
- API-level compaction and prompt regressions passed: `go test ./cmd/createcode -run '^(TestCompactEndpointUsesCompactedHistory|TestCompactErrors|TestRunPromptCoreContinuesUntilDoneAndPersistsPlan|TestPromptEndpointAcceptsGoalPlanAndPersistsIt|TestIdempotentPromptReplay)$' -count=1 -timeout=180s` — passed in 4.321 s.

The remaining 68 product packages had passed in the earlier filtered 69-package run. `cmd/createcode` had separately passed its 726-test run. The broad root package set has not been rerun in full after this narrow session fix; the focused session, agent, and API-path checks above cover its affected call chain.

## Remaining work

The package suite gives broad behavior evidence, but it does not prove all 209 declared operations, request variants, failure paths, or caller/subject boundaries. Next, build an operation-to-execution ledger from the OpenAPI contract, route handlers, and actual test calls. For each operation, record the concrete request, expected status and persisted/observable effect, fixture type, result, and untested branches. Prioritize unexecuted operations and mutation/authentication boundaries. Keep provider/network-dependent operations clearly separated from isolated local fixtures, and do not infer that a route is accepted merely because it is registered or has a test name.

## Operation-level verification started

`scripts/api-test-inventory.py` regenerates `docs/autonomy/api-operation-test-map-2026-11-02.csv` from `docs/openapi.json`. Literal test-source references are only navigation hints; helper-composed paths can be absent, and the CSV `runtime_status` changes only when an executed test is recorded. Do not interpret candidate references as coverage.

The first additional successful-operation batch covers 16 operations: ready/status, agent injection, ask-user question list/answer, GitHub issue detail/list, PR list/review comments/fix prompt, Git staging, Git branch listing and paginated history, and workspace file tree/read/inline edit. The focused runs passed:

`go test ./cmd/createcode -run '^(TestReadinessAndStatusRoutes|TestInjectAndQuestionRoutes|TestGitHubReadRoutesUseInjectedRunner|TestGitStageRouteStagesOnlyRequestedPath|TestGitBranchAndHistoryRoutes)$' -count=1 -timeout=180s`

After the implementation and route-level tests were added, `go test ./cmd/createcode -count=1 -timeout=10m` passed in 227.272 seconds. The focused route batch was rerun after adding GitHub query-forwarding and upstream-error assertions and passed in 1.377 seconds.

This uncovered a testability/consistency defect in `GET /api/v1/github/issues`: it called `github.Exec` directly while sibling GitHub handlers used the injected `s.gh` runner. It now uses `s.gh`; the endpoint is exercised with synthetic GitHub CLI responses, with no network or credentials. The new route tests also assert forwarded query parameters, upstream error handling, delivered answers, exact Git staging scope, and history pagination. Sixteen rows in the CSV have `VERIFIED_SUCCESS`; the other 193 remain unverified.

The active overall goal remains open: the API-wide per-operation execution, remaining defects, packaged Windows/Wails behavior, and any external-service behavior have not been fully accepted by this checkpoint.

## Follow-up operation execution — 2026-11-02

Re-ran a focused set of existing positive-path lifecycle tests, covering storage/about/usage, session and bulk export/import, backup/verification, doctor, templates/extensions/workflows, search, setup/devserver/browser, attachments/support/releases, parallel/voice, isolate, opinion/prompt, GitHub runs, and session workspace associations. All selected tests passed. `worktrees` remains unverified because its current test accepts either success or conflict without asserting the success payload.

Added `TestNotificationReadAllAndDeleteRoutes` to exercise notification read-all and deletion in addition to the existing list and individual-read test. It asserts marked count, unread-list state, deletion status, and the remaining notification IDs. The focused notification tests passed. The operation ledger now records **53 of 209** operations as `VERIFIED_SUCCESS`; **156 remain unverified**. This still does not cover every request variant, authorization branch, or external dependency, and the active goal remains open.

A second focused run covering agent CRUD, approvals, project and workspace settings, keymaps, plugins, model refresh, queue/schedule lifecycle, recovery, run detail/stop, logs, triggers, and trash/restore passed (`cmd/createcode`, 9.112 seconds). The corresponding rows were recorded only where the test asserted a successful response and/or observable state change. The ledger now records **96 of 209** operations as `VERIFIED_SUCCESS`; **113 remain unverified**. These are isolated local-server tests with temporary stores and synthetic providers, not packaged desktop or external-service acceptance.

A third focused run covered the `/files` alias, conditional `/fs` reads/writes, filesystem tree paging, file history, workspace changes/diff, UI settings preconditions, diagnostics, and Git workspace protection. All selected tests passed (`cmd/createcode`, 13.712 seconds). Added an explicit `/api/v1/files` alias regression because testing `/api/v1/fs` alone does not prove the alias route is connected. The operation ledger now records **107 of 209** operations as `VERIFIED_SUCCESS`; **102 remain unverified**. The Git action tests exercised protection/conflict paths only, so the success branch for that operation remains unverified.

A fourth focused run covered authenticated temporary-workspace Git status/show, the Git show snapshot authorization boundary, plus successful `/api/v1/git/action` branch switching and `/api/v1/git/commit` in a disposable repository. The route test asserts the selected branch, latest commit subject, and clean worktree after commit. All selected tests passed (`cmd/createcode`, 21.228 seconds). The operation ledger now records **111 of 209** operations as `VERIFIED_SUCCESS`; **98 remain unverified**.

A fifth focused run exercised session creation/read/update/delete, session changes/search, checkpoint listing and revert, comments including response/retry/resolution, message append/read/edit, plan decisions, rewind, compaction, per-session usage, verification, and clearing workspace associations. All selected tests passed (`cmd/createcode`, 7.123 seconds). The corresponding successful operation rows are recorded; **136 of 209** are now `VERIFIED_SUCCESS`, with **73 unverified**. This remains route-level test evidence and does not establish packaged desktop or production server behavior.

A sixth focused run covered GitHub repository/branch metadata, hooks and MCP configuration/trust, preview, profiles, skills, tools, news, update checking, changelog updates, and share create/list/delete. It passed (`cmd/createcode`, 5.314 seconds) using temporary workspaces and a local update-manifest fixture. The operation ledger now records **151 of 209** operations as `VERIFIED_SUCCESS`; **58 remain unverified**. Synthetic GitHub CLI responses have been tested, but live GitHub credentials/services, migrations, and provider-dependent paths remain separate acceptance questions.

A seventh focused run exercised SSE events and history, job/run/intent reads, combined logs, idempotency-operation status, health/version, and terminal APIs. It passed (`cmd/createcode`, 6.463 seconds). The Windows ConPTY lifecycle test now also reads an open terminal and resizes it, then submits `echo HTTP_TERMINAL_CHECK` in its temporary workspace and confirms captured output before stopping it. Those terminal-session lifecycle calls invoke handlers directly; `POST /api/v1/terminal` and the remaining listed HTTP routes use their registered HTTP server paths. The operation ledger now records **169 of 209** operations as `VERIFIED_SUCCESS`; **40 remain unverified**.

An eighth focused run exercised attachment rendering and protected template reads, migrations/apply with verified backup, restore into a separate temporary DB, housekeeping deletion of an expired fixture, rules, worktree list/create/remove, screenshot command expansion, purge flows, and error listing. All selected tests passed (`cmd/createcode`, 6.394 seconds) using isolated data and the configured screenshot command stub. The ledger now records **183 of 209** operations as `VERIFIED_SUCCESS`; **26 remain unverified**. The mutation tests used disposable stores/worktrees and did not touch user data.

## Ninth focused run: remaining 26 OpenAPI operations

The remaining 26 operations were exercised through the current HTTP handler using `httptest` and disposable local state. Added endpoint-level success-path coverage for request-diagnostics GET/PUT, GitHub PR detail/create/diff/review using an injected synthetic `gh` runner, safe command execution in a temporary isolated Git worktree, schedule detail/trigger, legacy session export and messages, per-session trash plus trash deletion, and workflow create/read/delete. Existing focused tests covered queue drain, reconciliation, run cancellation, session model GET/PUT, POST triggers, UI login/page, MCP publication, and share access.

The combined focused run passed: `go test ./cmd/createcode -run '^(TestDiagnosticCaptureGETAndPUT|TestDiagnosticEndpointIsNotCapturedByDiagnostics|TestGitHubPRDetailCreateDiffAndReviewRoutes|TestGitHubReadRoutesUseInjectedRunner|TestIsolateExecutesSafeCommandInTemporaryWorktree|TestQueueRunEndpoint|TestReconcileEndpoint|TestRunCancelEndpoint|TestScheduleDetailAndTriggerEndpoints|TestWorkspaceAuthorization.*|TestLegacySessionMessagesAndTrashRoutes|TestMessageEditEndpoint|TestSessionModelEndpoint|TestTrashPurgeRequiresAdminAndConfirm|TestTriggerPostReplayAuthorization|TestUICookieAuth|TestWorkflowCreateReadAndDeleteRoutes|TestMCPPublishResourcesAndPrompts|TestServeShareLifecycle)$' -count=1 -timeout=10m` — passed (`cmd/createcode`, 5.661 seconds).

The ledger now records **209 of 209** OpenAPI operations with at least one successful runtime path. This does not prove every error branch or every environment-dependent behavior; GitHub uses an injected fixture runner, MCP/share/UI are exercised through local handlers, and no packaged Wails or production service was involved. Prior negative-path and authorization tests remain separate evidence. The timeout and tool-heavy-conversation objectives have their own earlier test evidence and still require a final current-state audit before the overall goal can be called complete.
