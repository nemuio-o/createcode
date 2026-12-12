---
paths:
  - "cmd/**"
  - "internal/**"
---

# Go Server & CLI Rules

- Register every HTTP handler in `internal/server/serve.go` (`registerRoutes`) and add the same route to `apiroutes.Routes()` in `internal/apiroutes/routes.go`. Keep `internal/server.Serve` as the single implementation shared by `createcode serve` and `createcode-server`.
- Keep `docs/openapi.json` synchronized via `cmd/openapi-gen` and verify with its sync test whenever adding or modifying routes.
- Place every new CLI subcommand in its own file under `cmd/createcode/`; keep `main.go` dispatch-only.
- Write trust/config path tests relative to `os.UserConfigDir()` so they pass on Windows, macOS, and Linux.
- Never print or log provider API keys or bearer tokens. Use `internal/denial` to return structured cause/boundary/next-action denials.
- For `v0.10.0` cross-OS work: store only a 32-byte KEK in OS credential stores (macOS `keybase/go-keychain`, Windows DPAPI/`wincred`, Linux Secret Service + encrypted file fallback) and unify PTY via `aymanbagabas/go-pty`.
- Gate before finishing: `gofmt -l .`, `go build ./...`, `go vet ./...`, `go test -count=1 ./...`, `go test -race -count=1 ./...`.
