# Workflow cached replay after sequential cwd changes

Task: `audit-workflow-replay-cwd-authz-20261019`

Inspected repository/local instructions (no applicable AGENTS.md found), workflow handlers, workspace ownership checks, SQLite idempotency middleware/status handling, and existing workflow authorization/lifecycle/idempotency tests. Existing `TestWorkflowWorkspaceAuthorization` tested cached replay only before changing cwd; its ordinary-workspace checks used no cached key. The worktree already had modified and untracked files from other tasks, including serve.go changes. Those were preserved; this task did not update autonomy state or release blockers.

## Demonstrated bypass

Disposable Go test fixtures used local temporary SQLite stores, synthetic API tokens, two temporary sessions owned by different subjects, an ordinary temporary directory, and sequential `t.Chdir` calls. All new workflow requests use `dry_run=true`; workflow steps are inert marker strings and were never executed.

Before the correction, this command failed:

```powershell
go test ./cmd/createcode -run '^TestWorkflowReplayAfterCWDChange$' -count=1
```

After caching the owner's private dry-run, the foreign subject received HTTP 200, `Idempotent-Replay: true`, and `private-step-marker` in three cases using the same key/body/path:

- Ordinary cwd with the owner's session ID.
- Ordinary cwd without a session ID.
- The foreign subject's temporary cwd with its own session ID.

The middleware authorized only the current process cwd. Its cache scope did not retain the original workspace, so an authorized current cwd allowed disclosure from a different, private workspace.

## Correction and task files

- `cmd/createcode/serve.go`: workflow cache results retain the original absolute workspace and exact response string in an internal ledger envelope. Replay checks both the current workspace (existing guard) and original workspace before returning the original public response. The idempotency scope, body hash, pending/mismatch ordering, TTL, and execution/recovery logic remain unchanged. The envelope is never sent to HTTP clients.
- `cmd/createcode/serve_workflow_replay_cwd_test.go`: regression matrix for unchanged-cwd owner replay, foreign denial, both cwd changes, ordinary-workspace initial/repeated requests, owner replay after returning cwd, exact owner response equality, and legacy/pending safety-record preservation.
- `docs/archive/audit-workflow-replay-cwd-authz-20261019.md`: this evidence and limitations.

Legacy workflow cache entries without workspace metadata fail closed with HTTP 409 and no replay header. Their records are retained, and the operation is not executed again. Even owners must receive 409 for such entries because the original ownership cannot be established safely. New ordinary-workspace entries retain ordinary-workspace access semantics.

## Executed validation

Final focused command:

```powershell
go test ./cmd/createcode -run '^(TestWorkflowReplay.*|TestWorkflowWorkspaceAuthorization|TestWorkflowEndpoints|TestWorkflowWriteRunRequiresAdmin|TestIdempotentPromptReplay|TestIdempotency.*|TestExpiredTerminalInputStatusReturnsUnknown|TestTerminalPartialWriteIsReturnedAsUnknownDelivery)$' -count=1
```

PASS (`ok github.com/nemuio-o/createcode/cmd/createcode 4.820s`). This includes existing idempotency mismatch, in-flight, storage-failure, status-resolution, and expired-status unknown-result tests. The selected workflow tests only read definitions, request dry runs, or verify rejection before execution. No workflow shell steps were executed.

`gofmt` ran on both Go task files. `git diff --check` passed, with Git's LF-to-CRLF conversion warnings for existing worktree files.

## Limits and remaining risks

- This is a sequential local HTTP-handler audit on Windows, not concurrent cwd mutation testing. Middleware and handler still obtain process cwd separately; concurrent process cwd changes remain outside this task.
- Replay relies on the existing temporary-workspace ownership registry. Deletion/reclassification of ownership records and path aliases were not newly audited here.
- Existing legacy workflow entries intentionally lose replay availability until normal expiry. Cache records and pending results are not deleted or re-scoped to force retries. A rollback to an older binary would not understand the new internal workflow result envelope; mixed-version cache compatibility was not tested.
- No full repository suite, browser/native acceptance, paid APIs, production data, merge, release, unrelated PR changes, or S19–S22 work. No release blocker was closed.
