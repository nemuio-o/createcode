# Isolate workspace authorization audit

Task: `audit-isolate-workspace-authz-20261019`.

Contract: `requireAdmin` grants the command-execution capability, not temporary-workspace ownership. `requireWorkspaceSession` requires the owning session, exact assigned root, and matching recorded API subject, including for admin-scoped subjects and the configured admin fallback. `apiSubjectOwnsTemporarySession` likewise compares recorded subjects without an admin bypass. Ownerless legacy-workspace exceptions differ between existing helpers; this task preserves those rules rather than redesigning them. No AGENTS.md was found in the repository or checked ancestor directories.

Disposable HTTP reproduction used local SQLite, temporary Git repositories, two independently seeded admin-scoped subjects (owner/other), the configured fixture admin fallback, and a separate read/write subject. Only `echo isolate-fixture` was executed. Before the handler guard, foreign admins received GET 200 with managed-directory metadata and POST 200 with command output and a retained detached worktree. Missing/wrong session IDs also returned 200. The first matrix additionally exposed a test-fixture issue: SeedAPIToken does not replace an existing subject, so a second owner token was invalid; the non-admin fixture was corrected to a separate subject.

After handler protection, a separate failing replay test demonstrated that foreign admins and the non-admin reader still received the owner's cached POST 200 response. The final fix checks admin scope and existing workspace authorization before idempotency claim/replay, leaving the stored key scope unchanged. Isolate fallback authorization uses the process directory and ignores query cwd, matching its handler.

Files changed for this task:
- `cmd/createcode/serve_lifecycle.go`: guard isolate GET/POST; POST accepts sessionID.
- `cmd/createcode/serve.go`: isolate admin/ownership checks before cached replay.
- `cmd/createcode/workspace_authorization.go`: match isolate's omitted-cwd selection in the existing replay guard.
- `cmd/createcode/serve_isolate_authz_test.go`: disposable HTTP matrix and replay regression.
- `docs/archive/audit-isolate-workspace-authz-20261019.md`: this record.

The HTTP matrix covers unauthenticated requests, foreign admin subjects, configured admin fallback, missing/wrong session, owner, omitted cwd, non-admin scope, missing idempotency key, and ordinary workspaces. Denied POSTs are checked for absence of a created worktree; successful POSTs return the harmless fixture output. Replay covers owner success, foreign-subject denial, non-admin denial, and an ordinary cwd query attempting to override the temporary process-directory fallback.

Validation (Windows):
- Before fix: `go test ./cmd/createcode -run '^TestIsolateWorkspaceAuthorization$' -count=1` failed as described above.
- Before replay fix: `go test ./cmd/createcode -run '^TestIsolateWorkspaceAuthorization$/replay$' -count=1` failed with three unauthorized cached 200 responses.
- Final `go test ./cmd/createcode -run 'Test(Isolate|TemporaryWorkspace|Worktree|Lifecycle)' -count=1` passed (12.557s).
- Final `go test -race ./cmd/createcode -run '^TestIsolateWorkspaceAuthorization$' -count=1` passed (5.482s).
- `git diff --check` passed (exit 0; line-ending warnings only).

Limitations: the race detector run exercises the targeted HTTP regression, not adversarial concurrent filesystem replacement. Full repository tests, browser/native acceptance, external services, and deployment were not run. Existing path/lookup and legacy-owner semantics are reused. This closes only the tested isolate boundary; existing release blockers remain open. Pre-existing worktree deletion/collection changes, autonomy files, and scripts were preserved. No real user data, credentials, paid APIs, merge, release, PR changes, or S19–S22 work was used or performed.
