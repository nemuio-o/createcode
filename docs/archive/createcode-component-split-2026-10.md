# CreateCode component split: server / desktop / CLI (2026-10)

Status: stage A done and green in this workspace (`go build`, `go vet`,
`go test ./internal/server`, `gofmt -l` all clean 2026-10-31). Stage B part 1
done: `createcode run --server` / `CREATECODE_SERVER_URL` goes over HTTP through
`internal/client`, and `createcode chat` takes the same route. Default is still
in-process; see stage B below for what flipping it needs.

## Goal

Three components with explicit boundaries:

| Component | Entry point | Talks to |
| --- | --- | --- |
| Server | `cmd/createcode-server` | SQLite store, provider API, workspace |
| Desktop | `desktop/` (separate module, Wails v3 + React) | server over HTTP (`/desktop-api/` bridge, bearer token) |
| CLI | `cmd/createcode` | server over HTTP when `--server` / `CREATECODE_SERVER_URL` is set, store directly otherwise |

Before this change the HTTP API lived inside the CLI binary
(`cmd/createcode/serve.go`, `package main`), so "the server" could not be built,
tested or shipped without the CLI.

## Stage A (done): server as its own package and binary

Behaviour is unchanged: same routes, same auth, same flags, same defaults.

- `internal/server` (package `server`) now holds the whole HTTP surface: 13
  non-test files plus the 48 test files that exercise it, moved verbatim from
  `cmd/createcode`. Only the package clause changed.
- `cmd/createcode-server/main.go` is the new entry point. It accepts the same
  flags as before (`--addr`, `--max`, `--watch`), defaults to `127.0.0.1:8090`,
  and prints `version` / `--version`.
- `server.Serve(args []string) error` is the single entry point. `cmd/createcode
  serve` delegates to it, so the CLI keeps its old behaviour and there is no
  duplicated server code.
- Both binaries still refuse to start without `CREATECODE_SERVE_TOKEN` /
  `CREATECODE_TOKEN`; access control was not touched by the move.

Shared helpers that both sides used while in one package were extracted so the
server package does not import the CLI:

| Helper | New home |
| --- | --- |
| version | `internal/buildinfo.Version` |
| `store()` | `internal/session.OpenDefault()` |
| `truncateRunes` | `internal/core.TruncateRunes` |
| `budgetFromEnv` / `compactFromEnv` / `retriesFromEnv` | `internal/config` |
| `resolveModelID` | `internal/model.ResolveID` |
| `approvalTimeout`, `nonInteractiveApprover`, `subAgentRunner`, `projectRules` | `internal/agentrun` |
| `collectLogs` | `internal/activity.Collect` |
| `collectSupport` | `internal/supportbundle.Collect` |
| `lockWorkspace` | `server.LockWorkspace` (git action lock, shared by the CLI's `run-due`) |

The CLI keeps one-line wrappers for most of these so its call sites did not
move; those wrappers disappear in stage B.

## Stage B (in progress): CLI becomes an HTTP client

`createcode run` reaches the server over HTTP as soon as it is given an address:
`--server URL`, or `CREATECODE_SERVER_URL` in the environment (token from
`CREATECODE_TOKEN` / `CREATECODE_SERVE_TOKEN`). That path creates or reuses a
session through `POST /api/v1/sessions`, sends `POST /api/v1/prompt` and prints
the reply. The process never opens the database or the provider, so it does not
care whether the server is `createcode serve` or `createcode-server`.

- `internal/client` is the new client package: `Health`, `Version`,
  `CreateSession`, `Prompt`, RFC 9457 problem+json errors, bearer token and an
  automatic `Idempotency-Key` on every POST. Covered by
  `internal/client/client_test.go`.
- Flags the API cannot express yet (`--goal`, `--done`, `--max-turns`,
  `--system`, `--auto-commit`, `--profile`) are rejected with a clear message on
  the server path instead of being silently dropped. `--template`, `--include`
  and `--agent` are expanded by the CLI before the request, so they still work.
- `--local` (or no address at all) keeps the in-process behaviour. Flipping the
  default to "always HTTP" is the remaining step and needs two decisions first:
  autostart/discovery for "CLI with no server up", and a server-backed harness
  for `cmd/createcode/modes_test.go`, which drives `runCmd` against a fake
  provider in-process.
- `createcode chat` follows the same `--server` / `CREATECODE_SERVER_URL` route:
  the line loop, `:q` and `:session` stay local, every turn runs on the server.
  Two gaps remain by design: it is not streaming (the reply arrives when the
  turn finishes), and an approval request raised by a server-side run cannot be
  answered from the CLI — the server's policy decides. Build-mode tools that
  need a human are approved in the desktop app until `/api/v1/runs/{id}/intents`
  and `/api/v1/events` are wired into the CLI loop.

## Verification

Stage A is only "green" when CI reports, for the repository root:

```
gofmt -l .
go build ./...
go build -o /tmp/createcode ./cmd/createcode
go build -o /tmp/createcode-server ./cmd/createcode-server
go vet ./...
go test -count=1 ./...
go test -race -count=1 ./...
```

plus the `desktop-go` and `frontend` jobs unchanged. The CI `test` job now
builds both binaries explicitly.

Where the work stands (2026-11-01):

- Locally, on the operator's Windows machine and through
  `.agent/runner.ps1` / `.agent/smoke.ps1`: `go build ./...`,
  `go vet ./...`, `go test -count=1 ./internal/client ./internal/server
  ./cmd/...` (client 1.9s, server 36.5s, cmd 14.2s) and `gofmt -l .` (no
  output) all pass; both binaries build and the real server answers `/health`
  200, `/api/v1/version` `{0.0.3, api 1}`, and 401 on an unauthenticated call.
- `go test -race` cannot run on that machine (no gcc), and the two browser test
  packages (`internal/browser`, `internal/tool`) fail there for lack of a
  headless browser. Both are CI-only claims, unchanged by this split.
- The split is committed as `2303790` on `fix/createcode-recovery-safety` and CI
  was dispatched on that ref (run `41258161751`). Every run before it since
  2026-10-29 had failed in 3-5 s with "The job was not started because recent
  account payments have failed or your spending limit needs to be increased" —
  i.e. GitHub stopped starting jobs for this account, so those red checks say
  nothing about the code.
- That first real run: `CI-C Frontend`, `CI-D Safety Regression` and
  `CI-B Desktop Go (Windows)` passed; `test` got through gofmt, both binary
  builds and vet, then failed on one moved test,
  `TestTemporaryWorkspaceSubdirectoryCannotCreateUnboundShell`, which asserted a
  201 shell for the owner at its assigned root — impossible on Linux, where
  interactive terminals need Windows ConPTY (`400 interactive terminal currently
  requires Windows ConPTY`). The 409 boundary cases that give the test its name
  run on every platform; only the positive case is now guarded.
- The second run (`1519bd2`, run `41258489366`) is green on all four jobs:
  `test` in 5m2s — gofmt, both binary builds, vet, `go test ./...` and
  `go test -race ./...` all pass — plus `CI-B Desktop Go (Windows)` 1m49s,
  `CI-C Frontend` 1m19s and `CI-D Safety Regression` 54s. This is the parity
  gate above; every commit after it touches documentation only.

## Static boundary checks done (no compiler available)

The move was done without a working Go toolchain, so the package boundary was
proven by reading:

- no file under `internal/server` still says `package main`, and no `*Cmd(`
  call survives there;
- every identifier the moved code could need from its old package was grepped
  for in the files that stayed: all 71 moved files were matched against every
  top-level declaration of the 11 remaining `cmd/createcode` files (95
  functions/types/consts) plus the 14 test helpers that stayed. Only `serveCmd`
  (now `server.Serve`) and `lockWorkspace` (now `server.LockWorkspace`) were
  real cross-references, both fixed in `cmd/createcode/main.go`;
- test helpers that stayed in `cmd/createcode` (`startFakeProvider`, `chatText`,
  `setRunEnv`, `captureStdout`, `initCommitRepo`, ...) are referenced nowhere
  under `internal/server`, and server test helpers (`newTestServer`,
  `mustRequest`, ...) are referenced nowhere in `cmd/createcode`;
- every import in the edited files (`serve.go`, `serve_lifecycle.go`,
  `serve_monitor.go`, `logs.go`, `support.go`, `cmd/createcode-server`) still
  has a use.

If CI fails, expect it in one of these places first: an unlisted `package main`
symbol used by moved code, or an import left unused by a function that was
replaced with a delegation.

## What is explicitly not claimed

- No route, payload, scope or auth change. API version stays `1`.
- No release artefact or installer change yet; `createcode-server` is built,
  not packaged.
- Acceptance on a real Windows machine (WebView, DPAPI, SSE fault injection)
  is still outstanding and is unrelated to this split.
