---
paths:
  - "desktop/*.go"
  - "desktop/build/**"
---

# Desktop Wails v3 Shell Rules

- `desktop/` is a separate Go module (`createcode/desktop`). Run `cd desktop; go build ./...; go vet ./...; go test ./...` explicitly.
- Keep `desktop/` a pure HTTP client of `createcode-server` via `bridge.go`; never spawn or embed the server loop inside the Wails shell.
- Keep `-browser-dev` strictly isolated from the live DB and DPAPI store; browser-dev drafts must fail closed (501).
- Linux GTK4 / WebKitGTK 6.0 safety: always wrap `(*Menu).Update()` calls in `application.InvokeSync(...)` to avoid GTK4 `GMenu` thread-safety SIGSEGV (Wails #6649), and provide `WebviewGpuPolicyNever` fallback for Nvidia white-screen issues.
- macOS safety: keep `.app/Contents/Resources/` read-only after signing, store mutable data under `~/Library/Application Support/`, and use `keybase/go-keychain` (never `/usr/bin/security` subprocess wrappers).
