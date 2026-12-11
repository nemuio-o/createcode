# Non-UI unit integration 3 (2026-10-25)

## Scope

- Worktree: `C:\src\cc-nonui\integration3`, branch `integration/nonui3`
- Base: `origin/master` = `d47d4e0`
- Toolchain: Go 1.27.0, Windows x64
- Constraint: `desktop/**` and `docs/createcode-ui-acceptance-2026-10.md`
  kept identical to `origin/master`.

## Merge order and results

Every merge used `git merge --no-ff <branch>` in the prescribed order.
`go build ./...` returned 0 after every merge.

| # | Branch | Tip | Merge commit | Build |
|---|--------|-----|--------------|-------|
| 1 | `unit/sandbox` | `b5232f0` | `83bb664` | 0 |
| 2 | `unit/sandboxfix` | `444dbb2` | `1874bd1` | 0 |
| 3 | `unit/onboard` | `b1683b1` | `b20c83f` | 0 |
| 4 | `unit/onboardfix` | `62118a7` | `f2c8bd8` | 0 |
| 5 | `unit/search43` | `0e40256` | `8b3a225` | 0 |
| 6 | `unit/retention` | `2593b51` | `8699387` | 0 |
| 7 | `unit/palette` | `34efcef` | `25775b9` | 0 |
| 8 | `unit/apispec` | `e226600` | `fae412f` | 0 |
| 9 | `unit/ledger` | `6618b21` | not merged | n/a |
| 10 | `unit/review` | `bc5fdd5` | `1c1deb4` | 0 |
| 11 | `unit/review2` | `f3090fd` | `0b64b5b` | 0 |

`unit/ledger` (`6618b21`) is already an ancestor of `origin/master` because
it was integrated by non-UI integration 2, so there was nothing new to merge.

## Conflicts and resolution

1. `cmd/createcode/serve.go` (merge 6, `unit/retention`).
   Retention added `retentionBase` next to the share store field; kept both
   `shares *share.Store` and `retentionBase string`.
2. `internal/config/config_test.go` (merge 6, `unit/retention`).
   Onboardfix owns the credential-safety tests plus the
   `writeProjectConfigFile` helper; retention owns
   `TestResolveEnvForDropsCreatecodeOverrides`. Kept both complete test sets.
   `internal/config/config.go` auto-merged; both the onboardfix changes
   (`resolveAPIKey`, `KeyEnvAllowed`, `trustedBaseURL`, `Config.Warnings`,
   `--allow-env`) and retention's `childEnvBlocked` / `ResolveEnvFor`
   filtering remain.
3. `cmd/createcode/serve.go` (merge 7, `unit/palette`).
   Both branches added an import; kept `internal/i18n` and
   `internal/keymap`.
4. `cmd/openapi-gen/main.go` (merge 8, `unit/apispec`).
   Kept both the palette/keymap schemas (`KeymapBinding`, `KeymapConfig`,
   `KeymapResolution`, `CommandArg`, `PaletteCommand`, `CommandsResponse`)
   and the apispec schema set (share, diagnostics, questions, updates,
   rewind, MCP). The operations table auto-merged with both route groups.
5. `docs/openapi.json` (merge 8, `unit/apispec`).
   Generated file; resolved by regenerating with `go run ./cmd/openapi-gen`
   after fixing the generator. Result: 157 paths / 195 operations.

No conflict silently dropped either side. After each resolution:
`gofmt -l` on the resolved files was empty, `go build ./...` = 0, and
`go vet ./...` = 0.

## Final verification (on `0b64b5b`, clean tree)

| Command | Result |
|---------|--------|
| `go vet ./...` | exit 0 |
| `go test ./internal/... -count=1 -timeout=1800s` | ok |
| `go test ./cmd/createcode -count=1 -timeout=1800s` | ok (235.5s) |
| `go run ./cmd/ci` | result: passed (all 4 jobs) |
| `git diff --stat origin/master -- desktop docs/createcode-ui-acceptance-2026-10.md` | empty |
| `git diff --check` | empty |
| CI `gofmt` step | exit 0 |

CI jobs: go passed (887.58s), desktop passed (52.66s), frontend passed
(67.68s), safety passed (52.60s). Report: `ci-report.json`, `commit` =
`0b64b5b8166999555d7aad2ac9d71760f293c705`, `dirty` = false,
`result` = `passed`.

## Unresolved / notes

- **filetree 未統合**: `unit/filetree` is still in progress and was
  deliberately not merged.
- The first full `go test ./internal/...` run flaked in
  `internal/agent` (`TestProcessStopLeavesUnknownIntentWithoutReplay`:
  `TerminateProcess: Access is denied`), a Windows process-kill timing
  issue unrelated to these merges (`internal/agent` is untouched by them).
  The test passed alone and the full internal suite passed on rerun.
- `docs/openapi.json` is generated; run `go run ./cmd/openapi-gen` after any
  route-table change.
- This evidence file is committed after the CI run above; it changes no Go
  code.
