# CreateCode Desktop

Wails v3 desktop client for the existing CreateCode HTTP API. The native app uses the standard Windows title bar. The browser verification mode serves the same built frontend and HTTP bridge on loopback.

## Build and run

Requirements: Go 1.27, Node.js 22.12 or newer, Windows WebView2 Runtime. Wails is pinned in `go.mod`; a globally installed Wails CLI is not required for these commands.

From `desktop/frontend`:

```powershell
npm ci
npm run build
```

From `desktop`:

```powershell
go test ./...
go vet ./...
go build -o bin/createcode.exe .
```

Run `bin/createcode.exe` for the native window, or `go run . -browser-dev` and visit `http://127.0.0.1:9147` for browser verification. Browser mode accepts an optional `CREATECODE_BROWSER_ADDR=127.0.0.1:<port>` to use a separate loopback port; it rejects non-loopback binds. Rebuild the frontend after changes; browser verification mode reads `frontend/dist` from disk. Native assets are embedded and require a new Go build. `Taskfile.yml` provides equivalent build/check/dev/run tasks when Go Task is installed.

For the bundled Windows Desktop package, run `Start-CreateCode.ps1` and choose Desktop. It starts the API on a named pipe whose ACL grants access only to the current Windows user, then opens the desktop without asking for a server token. Re-running the launcher uses the same per-user pipe name, so a restarted server reconnects without changing settings. Choose CLI in the same launcher to start `createcode chat` in the current project folder; if launched from the package directory, the launcher opens a folder picker first.

Standalone HTTP servers require a bearer token configured by the server operator in `CREATECODE_SERVE_TOKEN` (or legacy `CREATECODE_TOKEN`) before `createcode serve` starts. CreateCode has no endpoint to issue or recover that server token; the operator must provide the matching token and URL, or configure a new secret and restart the server if it was lost. The Desktop HTTP bridge accepts numeric loopback IP URLs only and blocks direct remote hosts. To use a remote server, establish a secure tunnel that exposes the server on a local loopback URL; the Desktop app does not create the tunnel. `CREATECODE_URL` and `CREATECODE_TOKEN` can initialize a standalone desktop bridge; credentials stay in process memory and are never returned to the frontend or written to UI storage. The per-user named-pipe mode is Windows-only and does not expose an HTTP listener.

Provider request retries are configured on the server with `CREATECODE_RETRIES` (at most 3 additional requests per model). When it is not set, only failures that may pass by themselves are retried: a lost or timed-out connection, or HTTP 408, 409, 429, and 5xx, up to 3 times after 5, 5, and 30 seconds. Set it to `0` to never send a request twice; a connection loss can hide whether a provider processed and billed the request. Retry counts apply to both the primary and configured fallback model; 429 responses use a longer bounded delay. These retries do not replay tool calls because the agent has not received a usable tool request yet.

For frontend hot reload, first run the browser verification server, then run `npm run dev` in `frontend` and open `http://127.0.0.1:5173`. The local Vite proxy forwards `/desktop-api` to the browser verification server. No API authentication rules or CORS configuration on the backend are weakened.

## Implementation status

The authoritative status is in `../docs/createcode-ui-acceptance-2026-10.md`. The client includes configurable Home, notifications, chat, project/session tabs, a file tree and editor with conditional saves and three-way conflict review, anchored diff comments with independent AI response retries, Git status/history/actions and a server-owned Windows ConPTY shell. Closing a view does not cancel backend execution. Server settings use ETags and persist in SQLite. News uses an optional public HTTPS RSS/Atom feed; no source is configured automatically.

Shell sessions survive view changes but end when the server exits; the frontend reports a missing session rather than pretending to restore its process. Shell output uses xterm.js with VT rendering and server resize support. Editing binary, invalid UTF-8 or files larger than 2 MB is refused. Diff comments can be reanchored to a file and diff side with a preview and explicit confirmation. Non-Windows interactive terminals are explicitly unsupported.

For an isolated browser check without AI credentials, run `CREATECODE_UI_SMOKE=1 go test ./cmd/createcode -run '^TestDesktopBrowserHarness$' -v -timeout 30m -count=1` from the repository root (set the environment variable using your shell). The opt-in harness prints its temporary Git workspace and serves the real API on loopback port 18092 with a local fake executor. It never reads provider credentials or uses the normal user database.

The static HTML files in `../docs` are reference material and are not bundled into this application. No production backend or user database is started or modified automatically by this client.
