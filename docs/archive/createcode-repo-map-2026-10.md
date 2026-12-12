# CreateCode repo map / data contract (2026-10)

For AI readers: ground UI work in these real types. Sample content in
`createcode-*-design-2026-10.html` is invented; do not treat it as schema.
Fields below are quoted verbatim from code verified 2026-10-15.

## Layout

- `cmd/createcode/` CLI entrypoint; `cmd/createcode-server/` HTTP API
  entrypoint. Both are thin `main` packages over shared `internal/` code.
  `docs/` specs, plans, mocks. `desktop/` desktop app (separate module).
- The HTTP server lives in `internal/server` (package `server`, exported
  `server.Serve(args)`); `cmd/createcode serve` calls the same function, so
  the two binaries cannot drift. Moved there 2026-10-31.
- Helpers the server and the CLI both need live outside both: `buildinfo`
  (version), `session.OpenDefault`, `core.TruncateRunes`, `config.*FromEnv`,
  `model.ResolveID`, `agentrun` (approver/runner/rules/timeout),
  `activity.Collect`, `supportbundle.Collect`.
- `internal/client` is the client side of the API: `client.New(baseURL, token)`
  / `client.FromEnv()` (`CREATECODE_SERVER_URL`, `CREATECODE_TOKEN`), `Health`,
  `Version`, `CreateSession`, `Prompt`, problem+json errors, automatic
  `Idempotency-Key`. `createcode run --server URL` uses it; the desktop app
  still speaks HTTP through its own Wails bridge.
- The legacy `ui/` package and its `/ui` SSR login page were deleted on
  2026-10-31; the store is browsed only through the API and the desktop app.
- Wails WebView code lives in `desktop/` (own Go module); there is no
  `frontend/` / `web/` / `app/` at the repository root.
- Module `github.com/nemuio-o/createcode`. `go build ./...` clean
  (2026-10-15). Full test-green not verified.

## UI data types

- Notices come from the server (`internal/notify`, `/api/v1/notifications`)
  and the desktop frontend's own types; there is no shared `ui/` model
  package any more.
- Changes come from the API (`/api/v1/sessions/{id}/changes`); persisted UI
  layout state is owned by the desktop app, not by a root-level package.

## Domain types (`internal/`)

- `Session{ID, Title, CWD, Model, Mode, Pinned, Archived, TokensIn,
  TokensOut, CreatedAt, UpdatedAt}`, `Project{Path, Name, ...}`.
  (`internal/session/store.go`)
- `taskgraph.Task{ID, Deps}` is a DAG dependency node, NOT a user-facing
  task. No UI-task type exists. (`internal/taskgraph/taskgraph.go`)
- Runs/jobs: `internal/run/run.go` (`Run`, `Job`); GitHub runs
  `internal/github/github.go`. Fields unverified here — read code first.
- Domain notifications: `Notification` in findings (`internal/.../
  findings.go`). Fields unverified — read code first.

## Gaps (binding required before wiring designs)

- UI task-center "task" (progress / state / approval) has no backend
  counterpart. Needs a view-model or a new type.
- S5 threads / merge-state / auto-merge have no backend counterpart
  (`ChangeSet` is staged/unstaged only).
- S6 tabs map to `Tab`/`Window`/`Layout`, but per-file scroll position
  and selected-tab persistence need confirmation against code.
- Retention figures in the S0 mock (30/90/14 days) are invented. Real
  retention is independent per §C, but no code pointer is established.

## Screen-to-type pointers

- S0 Task-Center reads `Notice` / `Session` (+ future task view-model).
- S5 Changes reads `Change` / `ChangeSet` (+ future thread model).
- S6 Files/Editor reads `Editor` / `Tab` / `Window`.
