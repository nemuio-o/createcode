---
name: cc-go-backend
description: "CreateCode Go 1.27 backend, HTTP/SSE API, CLI, security, and cross-OS implementation checklist. Use when editing cmd/** or internal/**, or pass explicitly to cmdc via --no-skills --skill .claude/skills/cc-go-backend."
paths:
  - "cmd/**"
  - "internal/**"
---

# CreateCode Go Backend Checklist

Follow these project-specific invariants whenever modifying Go code in `cmd/` or `internal/`.

## 1. Cross-OS Paths & Live Data Isolation
- Resolve config/cache/state directories via `os.UserConfigDir()`, `os.UserCacheDir()`, and `filepath.Join` — never hardcode `~/.createcode` or Unix-only paths.
- Never read, migrate, or mutate the operator's live `~/.createcode` database during development or tests. Always use `t.TempDir()` or an isolated test data directory.

## 2. HTTP / SSE API & OpenAPI Contract
- Keep route handlers, request/response structs, and the OpenAPI spec strictly in sync.
- Whenever an HTTP endpoint or payload changes, flag that `desktop/frontend` API types must be regenerated (`npm run generate:api`) and verified.
- SSE streams must support `Last-Event-ID` replay/resumability and clean context cancellation (`r.Context().Done()`) so mobile PWA reconnects recover without dropping events.

## 3. Security & Trust Boundaries
- **Secrets**: Store credentials through `SecretStore` (32-byte KEK + AES-256-GCM + OS keyring fallback). Never log tokens, API keys, or decrypted secrets, and never commit `.env` or `teapot.config.json`.
- **Workspace Trust**: Untrusted repositories must block auto-execution of repo hooks, MCP servers, and shell commands until explicitly trusted.
- **PTY / Process**: Use `aymanbagabas/go-pty` (cross-platform ConPTY/Unix PTY) instead of Unix-only `creack/pty`.
- **MCP**: Target MCP protocol `2026-07-28` compliance for server/client transport and capability negotiation.

## 4. Error Handling & Concurrency
- Wrap errors with `%w` and actionable context; never swallow errors silently.
- Guard shared state with explicit synchronization (`sync.Mutex`, `sync.RWMutex`, channels, or `atomic`) and ensure goroutines terminate cleanly via `context.Context`.

## 5. Mandatory Verification Before Reporting Done
Run and report exact pass/fail output:
```powershell
go vet ./...
go test -race ./...
```
If only a targeted package was changed during iteration, run its package tests with `-race` first, then run the full suite before final completion.
