# Final verification: non-UI roadmap completion (2026-10-25)

## Scope and baseline

- Worktree: `C:\src\cc-nonui\final2`
- Branch: `unit/final2`
- `HEAD`: `b5980449e7b5fcbb0da3aead697db935be5314cb` (`fix(config): apply loopback and key-env restrictions`)
- HEAD tree: `5cfd9a38c6748199b9ae913496575e4543d7947c`
- Local `origin/master`: `b5980449e7b5fcbb0da3aead697db935be5314cb`
- Working tree at start: clean (`git status --porcelain` empty)
- Toolchain: Go 1.27.0 windows/amd64, gcc 16.2.0 (MinGW-W64), PowerShell 5.1
- Constraints: no Go source changes, no network, no GUI, do not edit `desktop/**` or
  `docs/createcode-ui-acceptance-2026-10.md`.

The handoff named `origin/master` = `cadea8a` as the base. At execution the local
`origin/master` ref (not fetched) and `HEAD` were both `b598044`, which is one
commit after `cadea8a`. This report records the refs actually present in the
worktree; no fetch was performed.

## Commands and results

All commands ran from the worktree root unless noted. Generated binaries and CI
output are under `%TEMP%\opencode\nonui-final-verify` and are not committed.

| # | Command | Exit | Result |
|---|---------|------|--------|
| 1 | `git log --oneline -1` | 0 | `b598044 fix(config): apply loopback and key-env restrictions` |
| 2 | `git status --porcelain` | 0 | empty |
| 3 | `git rev-parse origin/master` | 0 | `b5980449e7b5fcbb0da3aead697db935be5314cb` |
| 4 | `go build -o <temp>\createcode.exe ./cmd/createcode` | 0 | build OK |
| 5 | `<temp>\createcode.exe version --json` | 0 | `{"version":"dev","commit":"","date":""}` (plain build; no ldflags) |
| 6 | `powershell -NoProfile -ExecutionPolicy Bypass -File scripts\build-release.ps1 -Version 0.0.0-final-verify -OutDir <temp>\release -SkipFrontend` | 0 | release exe + zip + `.sha256` produced |
| 7 | `<temp>\release\createcode.exe version --json` | 0 | `{"version":"0.0.0-final-verify","commit":"b598044","date":"2026-10-24T23:20:00Z"}` |
| 8 | `go run ./cmd/ci -jobs go -report <temp>\ci-report-final.json -logs <temp>\ci-logs -require-clean -keep-going` | 0 | `result: passed`, all 5 Go steps exit 0 |
| 9 | `<temp>\createcode.exe gate list --json` (before recording) | 0 | 12 gates, all `unverified`, all `records: 0` |
| 10 | `<temp>\createcode.exe gate record G-PB-07 ...` | 0 | `result: pass`, 1 record |
| 11 | `<temp>\createcode.exe gate record G-PB-08 ...` | 0 | `result: pass`, 1 record |
| 12 | `<temp>\createcode.exe gate record G-PB-12 ...` (first attempt) | 1 | `result: fail`; harness quoting artifact, see below |
| 13 | `<temp>\createcode.exe gate record G-PB-12 ...` (corrected) | 0 | `result: pass`, second record |
| 14 | `<temp>\createcode.exe gate list --json` (after recording) | 0 | G-PB-07/08/12 `pass`; the other 9 `unverified` |

The release script was run with `-SkipFrontend` because the default path runs
`npm ci` and `npm run build`, which would require the network. No signing was
attempted.

### CI report summary

`ci-report-final.json`:

- `commit`: `b5980449e7b5fcbb0da3aead697db935be5314cb`
- `dirty`: `false`
- `result`: `passed`
- window: `2026-10-24T23:20:17Z` to `2026-10-24T23:37:12Z`
- `go` job: `passed` in 1014.05 s

| Step | Command | Exit | Seconds |
|------|---------|------|---------|
| gofmt | `gofmt -l .` | 0 | 8.69 |
| build | `go build ./...` | 0 | 2.75 |
| vet | `go vet ./...` | 0 | 3.04 |
| test | `go test -count=1 ./...` | 0 | 361.10 |
| test-race | `go test -race -count=1 -timeout=1200s ./...` | 0 | 638.43 |

Only the `go` job was executed. The `desktop`, `frontend`, and `safety` jobs run
`npm ci`, which contacts the npm registry; the no-network constraint excluded
them. A full four-job clean CI therefore remains unverified.

## Generated artifacts

| Artifact | Size (bytes) | SHA-256 |
|----------|--------------|---------|
| `<temp>\createcode.exe` (plain `go build`) | 24,322,560 | `3A564BA22395AB4B8C1B33D7BD179BF4C8A8D68AB7B6ADC1B453BEF9D16BC500` |
| `<temp>\release\createcode.exe` (ldflags) | 16,572,416 | `B63F745A9E5A7E41D296FAEC24732B87985AE33BE93C1BE9991DBC5C4FE500C0` |
| `<temp>\release\createcode-0.0.0-final-verify-windows-amd64.zip` | 6,932,491 | `8FCD024F151B9716F967D871A4A4425299EE5224D38DB94B95E136671AED166A` |

The zip `.sha256` file contains the zip hash and file name. The release exe
embeds `0.0.0-final-verify`, `b598044`, and `2026-10-24T23:20:00Z`.

## Gate evidence (G-PB-01 to G-PB-12)

Status below is `createcode gate list` at `b598044`. Evidence is stored in
`docs/gates/<id>.json`. Only commands that could run offline were recorded.

| Gate | Requirement | Status | Evidence / reason |
|------|-------------|--------|-------------------|
| G-PB-01 | PB-A1 / RV-01 | unverified | Real web fetch, domain/SSRF policy, and approval require a network/provider and were not run. |
| G-PB-02 | PB-A2 / RV-02 | unverified | Requires a configured real web-search provider. |
| G-PB-03 | PB-A3 / RV-03 | unverified | Plan/TODO persistence plus TodoCard UI connection needs the GUI. |
| G-PB-04 | PB-A4 / RV-04 | unverified | Manual compact end-to-end (`/compact`, API, focus) was not exercised; no offline gate command recorded. |
| G-PB-05 | PB-A5 / RV-06 | unverified | `@` mention and file-tree UI need the GUI. |
| G-PB-06 | PB-A6 / RV-07 | unverified | OS notification/tray behavior needs the GUI and shell integration. |
| G-PB-07 | PB-A7 / RV-10 | pass | `docs/gates/G-PB-07.json`, 1 record. Fake-provider tests assert one JSON object from `run --json`: `TestRunJSON` and `TestRunJSONAutoContinueEvents`; plus `findstr --json main.go`. No real provider call. |
| G-PB-08 | PB-A8 / RV-11 | pass | `docs/gates/G-PB-08.json`, 1 record. `TestResolveRelativePathsStayConfined`, `TestResolveAbsoluteExtraRoots`, `TestAddRoot`, `TestRunIncludeErrors`; plus `findstr --add-dir main.go`. CLI wiring source-checked, not exercised end-to-end. |
| G-PB-09 | PB-B1 / RV-05 | unverified | Plan approval gate (plan to approval to build) needs the GUI. |
| G-PB-10 | PB-B2 / RV-08 | unverified | MCP OAuth requires an external authorization server and browser flow. |
| G-PB-11 | PB-B3 / RV-09 | unverified | Native provider and credential storage require a real provider and DPAPI/account checks. |
| G-PB-12 | PB-B4 / RV-12 | pass | `docs/gates/G-PB-12.json`, 2 records (latest pass). `go test ./internal/attach`, plus `TestRunImagePartsReachProvider`, `TestRunImageErrors`, `TestAttachmentsRenderImageParts`, `TestChatImagePartsReachProvider`; plus `findstr --image main.go`. All wiring tests use a local fake provider. |

G-PB-12 note: the first record is `fail` because the recorded command lost its
embedded quotes and `cmd.exe` split the regex on `|` (`exitCode: 255`). The
corrected record runs one `-run` per command and exits 0. Both records remain
in the history; `StatusAt` uses the latest record for the same commit, so the
status is `pass`.

G-PB-07 note: this CLI does not implement `run --help` (it is an unknown flag).
The help/flag check therefore used `createcode help`, the source check
`findstr /C:"--json" cmd\createcode\main.go`, and the two offline JSON tests.
The run help text does not document `--json`, although the flag is parsed.

Same-HEAD caveat: all gate records are pinned to `b598044`. This report is
committed after recording, so the new commit has a different HEAD and
`createcode gate list` at that new HEAD reports the gates as `unverified`
again. The history and the `pass` status at `b598044` remain intact; re-record
at the new HEAD if a same-HEAD status is required there.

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
- A fresh manual review of this evidence commit.

## Known flaky tests

These Windows process-kill and timing-sensitive tests have flaked in earlier
non-UI integration runs; the present `go test` and `go test -race` runs were
green.

- `internal/run` `TestQueueChildProcessStopClassifiesBothRecords`
  (`taskkill` exit status 128).
- `internal/sandbox` `TestKillOnCloseKillsChildTree`
  (`parse pid: ... parsing "": invalid syntax`).
- `internal/agent` `TestProcessStopLeavesUnknownIntentWithoutReplay`
  (`TerminateProcess: Access is denied`).
- Real-time parallel tests such as
  `TestParallelIndependentBuildsPreserveQualityAndReduceElapsedTime`.

## Reproduction notes

- Build and gate commands are safe to rerun offline. `go run ./cmd/ci -jobs go`
  is the offline CI subset; do not run the default job set without network.
- Release output was written outside the repository, so no build artifact is
  part of the commit.
- `docs/autonomy/STATE.json` was updated with this worktree, branch, baseline
  HEAD, and timestamp.
