# Trigger mutation workspace authorization audit

Task: audit-trigger-mutation-workspace-authz-20261019

Inspected repository and ancestor instructions (no applicable AGENTS.md found), existing TestTriggersCRUD, TestTriggersEndpoint, TestTriggerReadWorkspaceAuthorization, server fixture setup, authentication/scope and idempotency middleware, requireWorkspaceSession, and trigger.Load/Save. Existing CRUD covered ordinary PUT, DELETE and invalid PUT; existing ownership coverage was GET-only. Pre-existing tracked and untracked changes were preserved.

## Demonstrated bypass and correction

POST/PUT /api/v1/triggers and DELETE /api/v1/triggers/{name} operate on os.Getwd(), ignoring requested cwd. Neither mutation handler checked workspace ownership. Before correction, `go test ./cmd/createcode -run '^TestTriggerMutationWorkspaceAuthorization$' -count=1` FAILED (2.137s): six cases per method (foreign, missing session, nonexistent session, another subject's session, foreign without session, and foreign with omitted cwd) returned 200 and changed protected configuration. The remaining cases passed.

Added one requireWorkspaceSession check in the POST/PUT branch and one in DELETE before configuration access. Both authorize the same captured root passed to Load/Save and take sessionID from the query, consistent with GET. No other handler behavior or unrelated route changed. The existing GET fix and other pre-existing serve_monitor.go modifications remain intact.

## Disposable regression evidence

New TestTriggerMutationWorkspaceAuthorization uses disposable SQLite/server fixtures, synthetic read/write tokens for two subjects, one temporary session per subject, and an ordinary temporary directory. It calls the HTTP middleware/router directly without starting server workers or watchers. Configurations contain inert prompt strings only. No triggers, workflow shell commands, real user data/credentials, paid APIs, merge/release, destructive user-data operations, S19-S22 work, acceptance claims, or release blocker closure were involved.

Each of POST, PUT and DELETE covers these eleven cases (33 total):

| Case | Expected result |
| --- | --- |
| Owner with owning session | 200 |
| Foreign subject with owning session | 403 |
| Owner without session | 409 |
| Owner with nonexistent session | 409 |
| Other subject with its own different session | 409 |
| Foreign subject without session | 409 |
| Unauthenticated | 401 |
| Invalid token | 401 |
| Owner, omitted query cwd | 200 |
| Foreign, omitted query cwd | 403 |
| Ordinary process cwd, requested temporary workspace, no session | 200 |

All non-fallback protected cases use a requested ordinary cwd distinct from the protected process cwd. The ordinary success case reverses those directories. Every case checks all three fixture configurations: denials must preserve their exact bytes; success must modify only the process directory. DELETE must retain the unrelated rule; POST/PUT must install the replacement rule. Fixtures are reset between cases.

## Exact task files and checks

- cmd/createcode/serve_monitor.go: six added authorization lines across the two mutation branches; pre-existing modifications preserved.
- cmd/createcode/serve_trigger_mutation_authz_test.go: new regression matrix.
- docs/archive/audit-trigger-mutation-workspace-authz-20261019.md: this evidence.

Executed after correction: `go test ./cmd/createcode -run '^(TestTriggerMutationWorkspaceAuthorization|TestTriggerReadWorkspaceAuthorization|TestTriggersCRUD|TestTriggersEndpoint)$' -count=1`: PASS (2.954s).

Executed `git diff --check`: PASS, with existing LF-to-CRLF warnings. No full suite was run.

## Limitations and remaining risks

Focused local Windows HTTP tests only; no browser/native acceptance. Tests cover authenticated mode plus ordinary compatibility (the existing CRUD test also uses authentication-disabled mode). Authentication-disabled deployments have no subject isolation guarantee. No new symlink/reparse-point, path-alias, concurrent ownership/filesystem/process-cwd race, error-injection, read-only scope, or idempotency replay coverage was added. POST replay middleware can serve a cached response without rerunning the handler; these tests use no idempotency key and establish authorization of actual configuration mutations, not cached response isolation. The correction depends on the existing workspace ownership helper and pre-existing local changes. Release blockers remain unchanged.
