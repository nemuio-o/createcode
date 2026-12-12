# Worktree collection authorization audit

Task: `audit-worktree-collection-authz-20261019`

The current working tree's GET/POST collection handlers lacked the existing
`requireWorkspaceSession` contract. The global authentication middleware already
rejected unauthenticated requests. A failing disposable two-subject HTTP test
demonstrated that an authenticated foreign subject with the owner's session ID
received GET 200 and POST 201; the POST created a worktree. Missing and incorrect
session IDs also succeeded. No real user data or credentials were used.

GET uses the process working directory and ignores the cwd query parameter.
Its reproduction therefore requires the server directory to be a temporary
workspace; the test uses `t.Chdir` into a disposable fixture. POST reproduced the
gap with an explicit temporary cwd. Both handlers now call the existing guard
before Git operations. POST accepts sessionID in its JSON body; GET takes it
from the query. Ordinary workspace selection and authorization behavior remain
unchanged.

Added `cmd/createcode/serve_worktree_collection_authz_test.go`; modified only
`cmd/createcode/serve_lifecycle.go` in production code. Existing deletion changes
in serve.go and serve_worktree_crud_test.go, autonomy records, and scripts were
present before this task and were preserved.

Validation on Windows, Go 1.27.0:

- Before guard: `go test ./cmd/createcode -run '^TestWorktreeCollectionAuthorization$' -count=1`
  failed with foreign GET 200/POST 201 and created worktrees, plus missing/wrong-session failures.
- After guard: `go test ./cmd/createcode -run 'Test(Worktree|TemporaryWorkspace)' -count=1`
  passed (9.973s).
- `go test ./internal/worktree -count=1` passed (11.144s).
- `go test -race ./cmd/createcode -run '^TestWorktreeCollectionAuthorization$' -count=1`
  passed (5.334s).
- `git diff --check` passed; Git reported line-ending conversion warnings only.

The final HTTP matrix covers unauthenticated, foreign, missing/wrong-session,
owner, POST cwd fallback, and ordinary workspace access, with checks that denied
POSTs leave no worktree. The race run exercises this targeted test, not a
concurrent adversarial filesystem attack. The full repository suite, external
services, and deployment were not tested. Existing guard semantics, including
unauthenticated local mode and ownership lookup/path handling, are reused rather
than redesigned. Release blockers and unrelated changes remain untouched; no
merge, release, or PR modification was performed.
