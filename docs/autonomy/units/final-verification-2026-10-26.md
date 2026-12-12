# Final verification: non-UI release evidence (2026-10-26)

## Scope and baseline

- Worktree: `C:\src\cc-nonui\finalverify`
- Branch: `unit/finalverify`
- Base / `origin/master` / `HEAD`: `533258f1e8d9d51a03b38d260319e084bcb5b749`
  (`docs: record integration9 merge and gate results`)
- HEAD tree: `56a7990e0ea3cbf890ccf239502208adb083e871`
- Working tree at start: clean (`git status --porcelain` empty)
- Toolchain: Go 1.27.0 windows/amd64, PowerShell 5.1
- Constraints: docs and gate evidence only, no Go source changes, no network, no
  GUI, no changes under `desktop/**` or
  `docs/createcode-ui-acceptance-2026-10.md`.

Generated CI output and `dist/` are not committed. `dist/` is gitignored.

## Commands and results

All commands ran from the worktree root. Exit code is the process exit code.

| # | Command | Exit | Result |
|---|---------|------|--------|
| 1 | `git log -1` | 0 | `533258f docs: record integration9 merge and gate results` |
| 2 | `git status --porcelain` | 0 | empty |
| 3 | `git rev-parse origin/master` | 0 | `533258f1e8d9d51a03b38d260319e084bcb5b749` |
| 4 | `go run ./cmd/ci -jobs go -require-clean -report <temp>\ci-report.json -logs <temp>\ci-logs` | 0 | `result: passed` |
| 5 | `go run ./cmd/createcode gate list --json` (before recording) | 0 | 12 gates, all `unverified`; records G-PB-07=1, G-PB-08=1, G-PB-12=2 |
| 6 | `go run ./cmd/createcode gate record G-PB-07 ...` | 0 | `result: pass`, 2 records |
| 7 | `go run ./cmd/createcode gate record G-PB-08 ...` | 0 | `result: pass`, 2 records |
| 8 | `go run ./cmd/createcode gate record G-PB-12 ...` | 0 | `result: pass`, 3 records |
| 9 | `go run ./cmd/createcode gate list --json` (after recording) | 0 | G-PB-07/08/12 `pass` at `533258f`; the other 9 `unverified` |
| 10 | `go run ./cmd/release -version v0.1.0-dryrun -out dist` | 0 | exe, zip, `.sha256`, update manifest produced; no publish |

The default four-job `go run ./cmd/ci` was not run: the `desktop`, `frontend`,
and `safety` jobs execute `npm ci`, which needs the network. To honor the
no-network constraint the single CI invocation selected the `go` job with
`-jobs go -require-clean`. A full four-job clean CI remains unverified.

### CI report summary

`ci-report.json`:

- `commit`: `533258f1e8d9d51a03b38d260319e084bcb5b749`
- `dirty`: `false`
- `result`: `passed`
- window: `2026-10-25T09:29:21Z` to `2026-10-25T09:47:58Z`
- `go` job: `passed` in 1116.43 s

| Step | Command | Exit | Seconds |
|------|---------|------|---------|
| gofmt | `gofmt -l .` | 0 | 20.54 |
| build | `go build ./...` | 0 | 7.62 |
| vet | `go vet ./...` | 0 | 4.15 |
| test | `go test -count=1 ./...` | 0 | 402.99 |
| test-race | `go test -race -count=1 -timeout=1200s ./...` | 0 | 681.11 |

## Generated release artifacts (dry run)

Command: `go run ./cmd/release -version v0.1.0-dryrun -out dist`
(`-publish` was not used; nothing was uploaded.)

| Artifact | Size (bytes) | SHA-256 |
|----------|--------------|---------|
| `dist/createcode_v0.1.0-dryrun_windows_amd64.exe` | 17,381,376 | `abb035278966197e22ef22f85a21a2ae5ccd798aea2deabcaccc0e886d8d2df6` |
| `dist/createcode_v0.1.0-dryrun_windows_amd64.zip` | 7,628,341 | `182bf5633df322067b4c4b3788c17d9c473ff9888c8312e664055a9eab88d9c7` |
| `dist/createcode_v0.1.0-dryrun_windows_amd64.zip.sha256` | 109 | `452e6e46c24c3db8e11cdbc298cf63df4e674531782486f497822cb938f37297` (file hash) |
| `dist/createcode_v0.1.0-dryrun_update.json` | 295 | `169756875174f8aedc56ae1d59fb6dc3dfc922924f6ca2c1e3465d53aff09913` (file hash) |

Zip contents:

| Entry | Uncompressed (bytes) | Compressed (bytes) |
|-------|----------------------|--------------------|
| `createcode_v0.1.0-dryrun_windows_amd64.exe` | 17,381,376 | 7,622,740 |
| `README.md` | 6,046 | 3,067 |
| `LICENSE` | 785 | 518 |
| `CHANGELOG.md` | 2,587 | 1,414 |

`createcode_v0.1.0-dryrun_update.json`:

```json
{
  "version": "v0.1.0-dryrun",
  "url": "https://github.com/nemuio-o/createcode/releases/download/v0.1.0-dryrun/createcode_v0.1.0-dryrun_windows_amd64.zip",
  "notes": "",
  "publishedAt": "2026-10-25T09:48:14Z",
  "sha256": "182bf5633df322067b4c4b3788c17d9c473ff9888c8312e664055a9eab88d9c7"
}
```

The release tool re-opened the zip, checked the manifest hash, and compared the
zip entry for the exe against the built exe before writing the manifest.

## Gate evidence (G-PB-01 to G-PB-12)

Status below is `createcode gate list` at `533258f`. Evidence is appended to
`docs/gates/<id>.json` and pinned to the same commit and tree. Only commands
that run offline were recorded. Gates that need the UI, a real provider, or an
external service were left `unverified`.

| Gate | Requirement | Status | Evidence / reason |
|------|-------------|--------|-------------------|
| G-PB-01 | PB-A1 / RV-01 | unverified | Real web fetch, SSRF policy, and approval need a network/provider and were not run. |
| G-PB-02 | PB-A2 / RV-02 | unverified | Requires a configured real web-search provider. |
| G-PB-03 | PB-A3 / RV-03 | unverified | Plan/TODO persistence plus TodoCard UI connection needs the GUI. |
| G-PB-04 | PB-A4 / RV-04 | unverified | Manual compact end-to-end (`/compact`, API, focus) was not exercised; no offline gate command recorded. |
| G-PB-05 | PB-A5 / RV-06 | unverified | `@` mention and file-tree UI need the GUI. |
| G-PB-06 | PB-A6 / RV-07 | unverified | OS notification/tray behavior needs the GUI and shell integration. |
| G-PB-07 | PB-A7 / RV-10 | pass | `docs/gates/G-PB-07.json`, record at `533258f`. `findstr /C:--json cmd\createcode\main.go`, `go test ./cmd/createcode -run TestRunJSON -count=1`, `go test ./cmd/createcode -run TestRunJSONAutoContinueEvents -count=1`. Fake provider only. |
| G-PB-08 | PB-A8 / RV-11 | pass | `docs/gates/G-PB-08.json`, record at `533258f`. `findstr /C:--add-dir cmd\createcode\main.go` plus `TestResolveRelativePathsStayConfined`, `TestResolveAbsoluteExtraRoots`, `TestAddRoot`, `TestAllowDirsEnv`, `TestRunIncludeErrors`. CLI wiring source-checked, not exercised end-to-end. |
| G-PB-09 | PB-B1 / RV-05 | unverified | Plan approval gate (plan to approval to build) needs the GUI. |
| G-PB-10 | PB-B2 / RV-08 | unverified | MCP OAuth requires an external authorization server and browser flow. |
| G-PB-11 | PB-B3 / RV-09 | unverified | Native provider and credential storage require a real provider and DPAPI/account checks. |
| G-PB-12 | PB-B4 / RV-12 | pass | `docs/gates/G-PB-12.json`, record at `533258f`. `findstr /C:--image cmd\createcode\main.go`, `go test ./internal/attach -count=1`, plus `TestRunImagePartsReachProvider`, `TestRunImageErrors`, `TestAttachmentsRenderImageParts`, `TestChatImagePartsReachProvider`. All wiring tests use a local fake provider. |

Same-HEAD caveat: the gate records are pinned to `533258f`. This report and the
gate history are committed together, so the resulting commit has a different
HEAD and `createcode gate list` at that new HEAD reports G-PB-07/08/12 as
`unverified` again. The `pass` evidence at `533258f` remains in the history.
Re-record at the new HEAD if a same-HEAD status is required there.

## Still unverified

- UI acceptance: `docs/createcode-ui-acceptance-2026-10.md` and all GUI-only
  gates (G-PB-03, G-PB-05, G-PB-06, G-PB-09).
- Real network and external services: web fetch/search (G-PB-01/02), MCP OAuth
  (G-PB-10), and real providers (G-PB-11). No billable API was called.
- Native provider end-to-end behavior and credential storage on Windows.
- Signing and distribution D6 (Azure Trusted Signing or OV certificate choice);
  the release artifact is unsigned.
- Full four-job clean CI (`go`, `desktop`, `frontend`, `safety`). Only the `go`
  job ran here; the npm-based jobs need network access.
- Wails/native packaging and the second-Windows-user check for G-P0-B.
- A fresh review of this evidence commit.

## Reproduction notes

- `go run ./cmd/ci -jobs go -require-clean` is the offline CI subset; do not
  run the default job set without network.
- `go run ./cmd/release -version v0.1.0-dryrun -out dist` is safe to rerun
  offline. It overwrites the same file names and does not publish.
- Release output stays in gitignored `dist/`; no binary is part of the commit.
- `docs/autonomy/STATE.json` was updated with the master hash and timestamp.
