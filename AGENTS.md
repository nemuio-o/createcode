# CreateCode — Instructions for Coding Agents

Cross-tool entry instructions for AI coding agents working in this repository.
Claude Code loads this file via `CLAUDE.md` (`@AGENTS.md`) and applies path-scoped
rules from `.claude/rules/` automatically when editing matching files.

## Start here (read on demand — do not preload everything)

| Document | Purpose |
| --- | --- |
| `docs/createcode-v0.10.0-roadmap.md` | Canonical roadmap to `v0.10.0` (Windows/macOS/Linux desktop; Android/iOS experimental, `v0.11.0+`) |
| `docs/createcode-handoff-2026-12.md` | Current branch state, verified flows, active next steps |
| `PRODUCT.md` | Who uses each surface, what they decide, and realistic test data |
| `DESIGN.md` | Visual tokens, layout, 3-OS desktop adaptations (plus experimental mobile), and UI verification bar |
| `PROJECT-MAP.md` | Module boundaries, entrypoints, and trust/data contracts |
| `KNOWN-ISSUES.md` | `v0.10.0` blockers, known defects, and operational constraints |

## Build & verification gates

Run `go`, `git`, `node`, `npm`, and `powershell` directly in this shell.
Complete all relevant gates before claiming a task is done.

```powershell
# Repository root (Go 1.27 — module github.com/nemuio-o/createcode)
gofmt -l .
go build ./...
go vet ./...
go test -count=1 ./internal/update ./internal/schedule ./cmd/release
go test -count=1 ./...
go test -race -count=1 ./...

# Desktop Go shell (separate Go module: createcode/desktop)
cd desktop; go build ./...; go vet ./...; go test ./...

# Desktop / Web frontend (React 19 + TypeScript 5.9)
cd desktop/frontend
Remove-Item Env:NODE_ENV -ErrorAction SilentlyContinue
npm ci
npm run check        # alias: npm run typecheck
npm test
npm run check:design
npm run build
```

## Non-obvious environment traps

1. **Clear `NODE_ENV` before `npm ci` or `npm test`.** `NODE_ENV=production` skips
   `devDependencies` (`tsx`) and strips React `act`, causing ~229 fake failures.
2. **Expect `npm test` to pass in full.** `VoiceInput.test.tsx` stubs
   `URL.createObjectURL` for jsdom's `Blob`, so a `VoiceInput` failure is now a real
   regression, not the old Node 24 `ERR_INVALID_ARG_TYPE` environment quirk.
3. **Leave CRLF files alone when `gofmt -l .` flags them.** CI normalizes line endings
   on Windows; rewriting line endings creates noisy diffs.
4. **Stop every spawned test process before finishing.** Never leave `createcode-server`
   (8090), `browser-dev` (9147), or Playwright Chromium running. Never kill processes
   by image name (you will kill the user's live server).

## Mandatory engineering rules

- **Keep authentication strict.** Require `CREATECODE_SERVE_TOKEN` / `CREATECODE_TOKEN`
  for non-loopback servers; loopback servers auto-generate `~/.createcode/serve-token`
  (0600). Never weaken auth to make a client connect.
- **Protect secrets and operator data.** Never print, log, or commit provider keys
  (`~/.createcode/secrets.json`). Do not edit or stage `docs/createcode-session-log-2026-10.md`,
  `.vite/`, or `teapot.config.json`. (Claude Code enforces Read/Edit denial for the session log and Edit denial for `teapot.config.json` via `.claude/settings.json` `permissions.deny`; `.vite/` and staging are not enforced there.)
- **Keep browser-dev isolated.** Browser-dev must never touch the live DB or DPAPI
  store; browser-dev drafts must fail closed (501).
- **Write UI copy in English wrapped in `t(en, ja)` with zero emoji.** Use work-focused
  terminology ("Running", "Waiting for approval"), never anthropomorphic phrasing.
- **Add new CLI subcommands in their own file under `cmd/createcode/`.** Keep
  `cmd/createcode/main.go` dispatch-only.
- **Keep `internal/server.Serve` as the single HTTP API implementation.** Both
  `createcode serve` and `createcode-server` call it so binaries cannot drift.
- **Preserve all worktrees and branches.** Do not delete sibling worktrees or the parent workspace checkout
  or remove branches unless explicitly instructed.
- **Separate implementation from product acceptance.** A green build/unit test proves
  code compiles; real acceptance requires real-machine evidence (Wails WebView, OS
  keychain/DPAPI/SecretService, SSE reconnect). For `v0.10.0`, Windows is accepted on a
  real machine and macOS/Linux through the automated launch-and-screenshot smoke job on
  GitHub Actions runners. Mobile viewport/push is experimental in `v0.10.0`; its
  real-device acceptance moves to `v0.11.0+`.
- **Use `gh workflow run ci.yml --ref <branch>` after committing** when running CI on
  branches outside the `push` trigger list (CI runs the committed ref).
