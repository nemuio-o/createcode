# Cached trigger POST authorization audit

Task: audit-trigger-post-replay-authz-20261019

Inspected repository status, ancestor and repository instructions (no applicable AGENTS.md found), middleware ordering, idempotency claim/replay/completion, requireWorkspaceSession, trigger handlers and Load/Save, disposable server setup, existing trigger read and mutation tests, and workflow replay/cwd coverage. Existing mutation evidence explicitly excluded cached POSTs. Completed mutation tests were inspected, not rerun. Pre-existing tracked and untracked changes were preserved.

## Demonstrated bypass

Before the correction, `go test ./cmd/createcode -run '^TestTriggerPostReplayAuthorization$' -count=1` FAILED (package 1.968s). A cached owner's POST response returned 200 with Idempotent-Replay:true and disclosed the private fixture name and prompt to a foreign subject, missing/nonexistent/different sessions, and the same unauthorized callers after process cwd changed to an ordinary workspace. A second protected process cwd also received the first workspace's cached response. A legacy response without workspace metadata was disclosed. Configuration bytes remained unchanged on these replays: this was response disclosure, not repeated mutation.

## Correction and exact task files

- cmd/createcode/serve.go: for keyed POST /api/v1/triggers only, capture and authorize actual process cwd before ledger access; retain workspace and original response in a trigger-specific ledger envelope; authorize stored workspace before replay. Legacy/unverifiable entries return 409 without deletion or re-execution. Existing scope, request hash, pending/mismatch ordering, TTL, completion and server-error retry behavior remain unchanged.
- cmd/createcode/serve_monitor.go: use the captured trigger workspace when supplied by middleware, ensuring execution and cache metadata refer to the same root. Existing authorization and unrelated changes remain intact.
- cmd/createcode/serve_trigger_post_replay_authz_test.go: new disposable two-subject loopback HTTP regression.
- docs/archive/audit-trigger-post-replay-authz-20261019.md: this evidence.

The handler continues to use process cwd and ignore query cwd. Both the current and cached workspace must authorize the request. Owner replay from an ordinary process cwd still returns the identical stored public response. Ordinary workspace replay remains shared between authenticated subjects as before. Stored responses cannot be safely assigned to a workspace retroactively, so old trigger entries now fail closed until normal expiry rather than risking duplicate configuration replacement.

## Fixture coverage and results

The regression uses isolated temporary SQLite storage, synthetic owner/other read-write tokens, a temporary session per subject and an ordinary temporary directory. httptest.NewServer serves only the HTTP handler; no server workers/watchers are started. Trigger definitions contain inert strings.

Seventeen sequential HTTP requests cover seed POST, identical owner replay, foreign denial (403), missing/nonexistent/other session denial (409), unauthenticated/invalid token denial (401), changed process cwd versus requested cwd, authorized replay after cwd change, ordinary cross-subject compatibility, another protected process cwd, legacy metadata denial and pending conflict. Every denied request and every replay checks all three configuration files for exact byte preservation. Seed writes check preservation of non-target files. Denials check for private name/prompt/path disclosure and absence of replay headers. Successful private replays check exact response bytes. Legacy and pending records are compared before/after and remain identical.

Executed checks:

- Before correction: focused regression FAILED as described above.
- After correction: `go test ./cmd/createcode -run '^(TestTriggerPostReplayAuthorization|TestIdem.*)$' -count=1` PASS (3.590s). The selected existing tests were TestIdempotentPromptReplay, TestIdempotencyMismatch422, TestIdempotencyInFlight409, TestIdempotencyStorageFailureDoesNotExecuteRequest, TestIdempotencyStatusCanResolveSessionCreationAndPrompt, and TestIdempotencyStatusReportsUnknownAfterExpiryAndDoesNotInferCreation.
- After strengthening response and non-target byte assertions: `go test ./cmd/createcode -run '^TestTriggerPostReplayAuthorization$' -count=1` PASS (2.087s).
- `git diff --check` PASS, with existing LF-to-CRLF conversion warnings.

## Limitations and remaining risks

Focused local Windows HTTP evidence only; no full suite, browser or native acceptance. No trigger execution, workflow shell command execution, real user data/credentials, paid APIs, merge/release, destructive user-data actions, S19-S22 work, or release blocker closure. Authentication-disabled deployments do not provide subject isolation. No new path-alias/reparse-point, concurrent ownership/filesystem change, ledger fault-injection or process-cwd race test was added. The captured root prevents dispatch from selecting a different cwd, but external changes to ownership or filesystem identity remain outside this sequential fixture audit. Existing workspace authorization and other pre-existing local changes remain dependencies. Legacy trigger cache entries returning 409 are an intentional compatibility limitation that preserves recovery records and avoids repeating writes. Release blockers remain unchanged.
