# Contributing to CreateCode

Thank you for helping. This guide covers how to build CreateCode, how to test
it without touching your real data, and how to send a change.

By contributing you agree that your contribution is licensed under the
[GNU Affero General Public License v3.0 only](LICENSE) (`AGPL-3.0-only`), the
license of this project.

## Ground rules

- **Security issues go to [SECURITY.md](SECURITY.md)**, never to a public issue.
- Be respectful. This project follows the
  [Contributor Covenant 2.1](https://www.contributor-covenant.org/version/2/1/code_of_conduct/).
  Report unacceptable behaviour privately to the maintainers through the
  contact listed on the `nemuio-o` GitHub profile.
- One topic per pull request. Open an issue first for large changes (new
  subcommands, API routes, storage formats, or UI flows) so we can agree on the
  direction before you write the code.

## Development setup

Requirements:

- Go 1.27 or later (see `go.mod`)
- Node.js 24 and npm (desktop and web frontend)
- Git
- Linux desktop builds also need GTK4 and WebKitGTK 6.0
  (`libgtk-4-dev libwebkitgtk-6.0-dev` on Debian / Ubuntu)

The repository has two Go modules: the root module
(`github.com/nemuio-o/createcode`: CLI, server, agent) and `desktop/` (the
Wails shell). The frontend lives in `desktop/frontend` (React 19 +
TypeScript).

```sh
# CLI and server
go build ./...
go run ./cmd/createcode help

# Frontend (clear NODE_ENV first: NODE_ENV=production skips dev dependencies
# and causes hundreds of false test failures)
cd desktop/frontend
npm ci
npm run build

# Desktop shell (needs the frontend build above)
cd ..
go build ./...
```

On Windows PowerShell, clear `NODE_ENV` with
`Remove-Item Env:NODE_ENV -ErrorAction SilentlyContinue`; on macOS / Linux,
use `unset NODE_ENV`.

## Test in isolation

Tests and local experiments must never read or write your real profile:
`~/.createcode`, `%APPDATA%`, `%LOCALAPPDATA%`, the OS keychain, DPAPI, or
Secret Service.

- Go tests use `t.TempDir()` and `t.Setenv` for `HOME`, `USERPROFILE`,
  `APPDATA`, `XDG_CONFIG_HOME`, and the `CREATECODE_*` paths. New tests must do
  the same; write config and trust paths relative to `os.UserConfigDir()` so
  they pass on all three desktop operating systems.
- UI scripts under `scripts/ui-e2e/` and Playwright (`desktop/frontend/e2e`)
  start CreateCode with a temporary home and refuse to run when the effective
  home or app-data directory is outside the system temp directory.
- Browser development mode (`go run -C desktop . -browser-dev`) never touches
  the live database or the credential store; draft endpoints there fail closed
  with `501`.
- Stop every process you start (`createcode-server` on 8090, browser-dev on
  9147, Playwright Chromium) by its PID. Do not kill by image name: you may
  stop someone's real server.

## Checks before you open a pull request

Run the gates that match what you changed. CI runs the same commands on
Linux, macOS, and Windows.

```sh
# Root module
gofmt -l .
go build ./...
go vet ./...
go test -count=1 ./...
go test -race -count=1 -timeout=1200s ./...

# Desktop shell
(cd desktop && go build ./... && go vet ./... && go test ./...)

# Frontend
cd desktop/frontend
npm ci
npm run check         # type check
npm test
npm run check:design  # ESLint, Stylelint, spacing audit
npm run build
```

If you change an HTTP route, register it in `internal/server/serve.go` and
`internal/apiroutes/routes.go`, regenerate `docs/openapi.json` with
`go run ./cmd/openapi-gen`, and keep `go test ./internal/server -run TestOpenAPISync`
green.

Visual changes to the desktop or web UI also need before/after screenshots at
1280x720 and 375px wide, in light and dark themes, attached to the pull
request.

## Project conventions

- **Authentication stays strict.** Non-loopback servers require
  `CREATECODE_SERVE_TOKEN`; never weaken auth to make a client connect.
- **Never log secrets.** Provider keys and bearer tokens must not appear in
  logs, errors, test output, or fixtures. Use fictional data in fixtures
  (`C:\src\example`, `/home/dev/example`), never real paths or project names.
- **New CLI subcommands** get their own file under `cmd/createcode/`.
- **UI text** is written in English and wrapped in `t(en, ja)` with a Japanese
  translation; no emoji; describe work states ("Running", "Waiting for
  approval"), not feelings. Use the design tokens in
  `desktop/frontend/src/tokens.css`; see [DESIGN.md](DESIGN.md).
- **Code comments and identifiers are in English.**
- Do not relax lint, accessibility, spacing, or end-to-end known-violation
  lists in the same change that adds a violation.

## Commits and pull requests

1. Fork the repository and branch from `master`.
2. Keep commits focused, with an imperative subject line
   (`server: reject expired browser sessions`).
3. Sign off every commit under the
   [Developer Certificate of Origin 1.1](https://developercertificate.org/):

   ```sh
   git commit -s -m "server: reject expired browser sessions"
   ```

   The `Signed-off-by:` line certifies that you wrote the change or otherwise
   have the right to submit it under this project's license. Maintainers
   ask for a sign-off before merging a pull request with unsigned commits.
4. Open a pull request against `master` describing what changed, why, and how
   you verified it (commands run, platforms tested, screenshots for UI).
   Say plainly what you did not verify.
5. A maintainer reviews every change. CI must be green before merge.

User-visible changes need an entry under `## Unreleased` in
[CHANGELOG.md](CHANGELOG.md).

## Reporting bugs

Open a GitHub issue with the CreateCode version (`createcode version --json`),
your operating system, the steps to reproduce, what you expected, and what
happened. Redact API keys, tokens, and private paths from logs before
attaching them.
