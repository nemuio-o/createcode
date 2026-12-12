# Workflow cwd capture consistency audit

Task: `audit-workflow-cwd-capture-consistency-20261019`.

Inspected the repository and ancestor/local instructions; no applicable AGENTS.md was found. Existing coverage in `serve_workflow_authz_test.go` and `serve_workflow_replay_cwd_test.go` checks workspace authorization, sequential cwd changes between requests, owner replay, foreign denial, ordinary-workspace replay, and retention of legacy/pending records. It did not change cwd between middleware and handler captures. Existing modified/untracked files, including earlier workflow replay corrections, were preserved.

## Demonstrated bypass

Added `TestWorkflowWorkspaceCaptureConsistency` using temporary local SQLite stores, synthetic tokens, an owner temporary session, and an ordinary temporary directory. Workflow definitions contain marker strings only. Every workflow execution request added by this task uses `dry_run=true`.

A channel barrier in the middleware's downstream handler pauses dispatch after idempotency captures/authorizes the ordinary cwd and claims the key. The test changes process cwd to the owner's private workspace, then resumes the real workflow handler through a ServeMux. This uses no production hooks, sleeps, or timing-dependent race attempts. The first owner request supplies its private session ID, so both independent authorization checks succeed.

Before the correction:

```powershell
go test ./cmd/createcode -run '^TestWorkflowWorkspaceCaptureConsistency$' -count=1
```

FAILED: the initial response contained `private-capture-marker`; both owner and foreign-subject replay from the ordinary cwd returned HTTP 200 with the same private marker. The cache envelope recorded the middleware's ordinary workspace while the handler read the private workspace. Thus the prior sequential-replay protection did not prevent this disclosure.

## Minimal correction and exact task files

- `cmd/createcode/serve.go`: add a private typed context key and attach the authorized middleware workspace to the request. Existing replay metadata and idempotency scopes are unchanged.
- `cmd/createcode/serve_lifecycle.go`: `handleWorkflowRun` uses that workspace when supplied; otherwise it captures cwd as before. Its existing workspace authorization remains in place.
- `cmd/createcode/serve_workflow_capture_test.go`: synchronized regression, ordinary owner/foreign replay compatibility, exact private owner replay equality, and foreign private denial.
- `docs/archive/audit-workflow-cwd-capture-consistency-20261019.md`: this report.

Only these incremental changes belong to this task; the broader Git diff of the two production files includes pre-existing work.

## Executed checks

```powershell
go test ./cmd/createcode -run '^(TestWorkflowWorkspaceCaptureConsistency|TestWorkflowReplay.*|TestWorkflowWorkspaceAuthorization|TestWorkflowEndpoints|TestWorkflowWriteRunRequiresAdmin|TestIdempotentPromptReplay|TestIdempotency.*|TestExpiredTerminalInputStatusReturnsUnknown|TestTerminalPartialWriteIsReturnedAsUnknownDelivery)$' -count=1
```

PASS: `ok github.com/nemuio-o/createcode/cmd/createcode 5.143s`.

This includes existing pending/in-flight, request mismatch, storage failure, legacy response record preservation, status resolution, expired unknown-result recovery, and partial terminal delivery checks. The legacy/pending workflow test verifies records are unchanged and no cached private marker is returned. The selected workflow tests dry-run, read/write definitions, or reject before shell execution. No workflow shell steps were executed.

```powershell
go test ./cmd/createcode -run '^TestWorkflowWorkspaceCaptureConsistency$' -count=10
```

PASS: `ok github.com/nemuio-o/createcode/cmd/createcode 4.519s` (ten synchronized runs).

`gofmt` ran on the new Go test. Production additions use Go formatting. `git diff --check` passed (existing LF-to-CRLF warnings only).

## Limits and remaining risks

The regression deliberately composes the real authorization/idempotency middleware and real routed workflow handler with a test-only barrier; it does not add a production synchronization hook. Subsequent replay/denial requests use the full server handler. This is local Windows handler evidence, not browser/native acceptance or a full repository test run.

The fix prevents new middleware/handler workspace mismatches. It cannot identify already cached envelopes incorrectly labeled by an older binary; no production cache was inspected or altered. Legacy workflow entries continue failing closed without record deletion. Existing recovery, TTL, shared ordinary-workspace cache scope, and cache-format/older-binary limitations remain. Registry reclassification, filesystem replacement/aliases, and other endpoints' cwd behavior were not audited here.

No real user data, credentials, paid APIs, merge, release, unrelated PR changes, S19–S22 work, or release-blocker closure.
