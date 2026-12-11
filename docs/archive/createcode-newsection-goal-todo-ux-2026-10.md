# New section and Goal/To-do UX implementation

Baseline: S12 PR #56, commit `8b968be53770a88d6b005eb804e2770253e29165`
Work branch: `ui/createcode-newsection-goal-todo`
Status: implementation complete; browser acceptance is partial; S12 product acceptance remains incomplete.

## Implementation roadmap

1. Hide Goal and Run history when the server has no corresponding data. Keep loading and error states distinct from an empty response.
2. Create server-owned temporary workspaces with durable operation identity, path checks, and explicit separation from project sessions.
3. Remove project and workspace selection from the New section composer while preserving its secure recovery and idempotency state machine.
4. Add a metadata-only first-response work-location suggestion and explicit project association controls. Association must not move files or change a run's working directory.
5. Run React, API, Go, and isolated browser checks. Preserve the S12 acceptance plan and its open blockers.

## Data contracts

The existing Run API supplies real run status and may supply `goal`; the client displays a non-empty Goal only when it is present. The Runs endpoint is execution history, not a structured task list. No structured To-do/subtask API or durable task-item contract was found, so this change does not synthesize To-do items or progress. The client labels actual run records as Run history. Loading and failed fetch states are rendered separately and do not imply that data is absent.

`CreateSession` now stores a session without implicitly adding its CWD to Projects. Explicit project-backed creation uses `CreateProjectSession`, which records the session and project in one SQLite transaction. New sections call `POST /api/v1/sessions` with `workspaceType: "temporary"` and omit `cwd`; the server chooses `<UserConfigDir>/CreateCode/workspaces/<session-id>`. The workspace path persists across app restarts and is not inserted into Projects.

Temporary session creation binds a hashed idempotency identity to the request-body hash in SQLite. A repeated identical operation resolves to the original session; reuse with different input is rejected. This durable mapping outlives the HTTP idempotency ledger TTL, but the client intentionally stops automatic replay when its recorded operation is 24 hours old. An expired, unresolved operation can therefore require manual server-state review while still avoiding blind duplicate creation.

Prompt execution validates that a temporary session uses only its own assigned workspace. The workspace association endpoint stores optional project metadata independently of session CWD and refuses association changes while that session has a live run. Association, copy, move, and Git operations are not triggered by model output.

The first temporary-session system instruction asks the model to answer the task first, then make one advisory work-location suggestion. It receives only names and paths for project records whose paths currently resolve to non-symlink directories. It instructs the model not to claim file inspection and treats the JSON metadata as untrusted. The suggestion is not parsed as an operation command.

## UX behavior

- New section presents task text, mode, and model. It does not expose a project picker, workspace path, or file attachment control.
- The server creates one isolated workspace at first send. A client-supplied CWD is rejected for temporary creation.
- Legacy recovered file paths are preserved and shown as a warning; sending is blocked until the user explicitly clears them. The application does not silently discard recovered input.
- The session header exposes an optional Associated project selector. It changes metadata only and is disabled during load, save, or a live run.
- Goal is absent without a non-empty Goal value. Run history is absent when empty and is never presented as a structured To-do list.

## Verification evidence

| Check | Result | Evidence |
|---|---|---|
| Frontend tests | Passed | `npm test`: 106 passed, 0 failed |
| Frontend type check | Passed | `npm run check` |
| Frontend production build | Passed | `npm run build` |
| Root Go vet/build | Passed | `go vet ./...`, `go build ./...` |
| Desktop Go tests/vet/build | Passed | `desktop`: `go test ./...`, `go vet ./...`, `go build ./...` |
| Targeted Go regressions | Passed after fixing one existing test assumption | `go test ./internal/session ./cmd/createcode -run 'Test(CreateSessionDoesNotAutomaticallyRegisterProject|CreateProjectSessionTracksWorkspaceAtomically|TemporarySession|SessionWorkspaceAssociation|IdempotencyStatusCanResolveSessionCreationAndPrompt|TemporaryWorkspaceSuggestion)' -count=1` |
| Temporary workspace path checks | Passed on Windows | Traversal is rejected. The test uses Windows directory junctions and verified that a linked root and linked session path are rejected; no symlink privilege skip occurred. |
| API isolation/idempotency | Passed in targeted Go suite | Repeated create resolves the same session/workspace; changed request is rejected; temporary workspace is absent from Projects; one session cannot prompt in another session's temporary CWD. |
| React New section behavior | Passed | No project/path picker, secure recovery state gate, manual association, debounce races, and response-loss recovery tests are included in `npm test`. |
| CI-D isolated safety test commands | Passed locally | Ran the exact backend package test set and React test list from `.github/workflows/ci.yml`; backend packages passed and all 63 React CI-D tests passed. |
| Isolated browser | Partial | Browser-dev on port `29149` connected to the dedicated fake-executor API on `18092`. New section screen was opened and visually inspected; no workspace/project selector was present. Browser-dev explicitly reports secure recovery unavailable and disables sending, so a send was not attempted. No production profile or normal DPAPI store was used. |
| Full root Go test | Passed | `go test ./...` passed after adjusting an old idempotency status fixture expectation; the targeted status regression also passed. |
| GitHub Actions | Failed before workflow steps | Automatic PR run `39120205536` failed all four jobs about three seconds after start; each job reported zero steps and no failed-job log was available. No rerun or manual dispatch was made. Local checks remain the available verification. |
| Windows Wails / DPAPI acceptance | Not verified | Not covered by browser-dev or these unit/API tests. Existing S12 release blockers remain open. |

## Remaining acceptance risks

- Windows access-control behavior for the per-user temporary workspace root has not been verified in Wails. `os.Chmod(0700)` is not evidence that Windows ACLs are correctly restricted.
- Durable creation records prevent duplicate session creation, but an expired (>24-hour) operation whose client recovery record is unavailable is intentionally not automatically replayed. Manual reconciliation may be needed.
- The existing workspace/file APIs are user-authenticated and accept workspace paths; prompt execution has a temporary-session ownership check, but this change does not introduce a general per-session filesystem ACL across every workspace endpoint.
- File attachment transfer to a newly created temporary workspace has no verified API contract. The composer therefore has no attachment control.
- No structured To-do API was found. Current run records must not be treated as structured subtasks.
- S12 Windows real-device acceptance, CI runner availability, ConPTY acceptance, and DPAPI crash recovery remain unresolved. This change does not grant product release approval.

## New API surface

- `POST /api/v1/sessions` accepts `workspaceType: "temporary"` without a client `cwd`.
- `GET`, `PUT`, and `DELETE /api/v1/sessions/{id}/workspace-association` manage an optional project association separately from the session workspace.

No automatic temporary workspace deletion is implemented. A future explicit discard and cleanup policy must account for active runs, unsaved edits, and retained recovery data.
