# Trigger read workspace authorization audit

Task: audit-trigger-read-workspace-authz-20261019

Inspected repository and ancestor instructions (no applicable AGENTS.md found), existing TestTriggersCRUD and TestTriggersEndpoint coverage, trigger.Load, workspace resolution, and the existing ownership helper before making changes. Existing tests covered CRUD/basic GET success but not temporary workspace subject isolation. Pre-existing tracked and untracked changes were preserved.

## Demonstrated bypass and correction

GET /api/v1/triggers loads .createcode/triggers.json from os.Getwd(), ignoring query cwd. Before correction it did not authorize that directory. The initial regression command `go test ./cmd/createcode -run '^TestTriggerReadWorkspaceAuthorization$' -count=1` failed: foreign subject, missing session, wrong session, foreign missing session, and foreign with omitted cwd all returned 200 containing the private fixture name and prompt. Owner, unauthenticated, and ordinary compatibility cases already behaved as expected.

Added three lines in the GET branch to call requireWorkspaceSession with the resolved process cwd and query sessionID before trigger.Load. This authorizes the directory actually read and retains existing cwd behavior. No mutation handlers or unrelated routes changed.

The regression uses disposable SQLite/server fixtures, synthetic read-scoped tokens for two subjects, temporary sessions for both subjects, inert trigger JSON, and disposable ordinary directories. Requests use GET only. No trigger watcher, trigger execution, workflow shell commands, real user data/credentials, or paid APIs were used.

Final matrix covers owner 200; foreign 403; missing, nonexistent, and another subject's session 409; unauthenticated 401; omitted query cwd owner/foreign behavior; and ordinary process cwd 200 even when query cwd names a temporary workspace. Temporary process cwd cases request an ordinary cwd, proving query cwd cannot bypass authorization. Success requires the actual directory's prompt marker; denied responses must omit the private marker and workspace path.

## Exact task files and validation

- cmd/createcode/serve_monitor.go: GET-only authorization check.
- cmd/createcode/serve_trigger_authz_test.go: HTTP regression matrix.
- docs/archive/audit-trigger-read-workspace-authz-20261019.md: audit evidence.

Executed final command `go test ./cmd/createcode -run '^(TestTriggerReadWorkspaceAuthorization|TestTriggersCRUD|TestTriggersEndpoint)$' -count=1`: PASS (2.437s). An earlier post-fix run also passed before adding the second subject's session case. `git diff --check`: PASS, with Git line-ending conversion warnings on tracked files, including pre-existing modifications.

## Limitations and remaining risks

Focused local Windows HTTP tests only; no full suite, browser/native acceptance, merge, release, release blocker closure, or S19–S22 work. Trigger mutation authorization, symlinks/path aliases, ownership changes or filesystem/process-cwd races between authorization and read, and deployments with API authentication disabled were not audited. The fix depends on existing requireWorkspaceSession and temporary workspace ownership resolution, including pre-existing local modifications. Ordinary workspace reads remain available under the existing authorization contract.
