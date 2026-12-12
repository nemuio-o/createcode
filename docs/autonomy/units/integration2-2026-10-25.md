# Non-UI unit integration 2 (2026-10-25)

## Scope

- Worktree: `C:\src\cc-nonui\integration2`, branch `integration/nonui2`
- Base: `origin/master` = `6618b21`
- Toolchain: Go 1.27.0, Windows x64
- Constraint: `desktop/**` and `docs/createcode-ui-acceptance-2026-10.md`
  kept identical to `origin/master`.

## Merge order and results

Every merge used `git merge --no-ff <branch>` in the prescribed order.
`go build ./...` returned 0 after every merge.

| # | Branch | Tip | Merge commit | Build |
|---|--------|-----|--------------|-------|
| 1 | `unit/share` | `0401c24` | `1e81fde` | 0 |
| 2 | `unit/ssh` | `d344801` | `2603abd` | 0 |
| 3 | `unit/i18n` | `3a181e2` | `a2f1397` | 0 |
| 4 | `unit/knowledge` | `183724d` | `8a2a3e1` | 0 |
| 5 | `unit/diag` | `e540e7f` | `99a08f2` | 0 |
| 6 | `unit/wiring` | `bbd568c` | `b93103a` | 0 |
| 7 | `unit/gates` | `a2cdd1d` | `98ed8ef` | 0 |
| 8 | `unit/sandbox` | `6618b21` | not merged | n/a |

`unit/sandbox` pointed at the same commit as `origin/master` (`6618b21`)
with no sandbox work committed, so it was not merged (see
"Unresolved / notes").

## Conflicts and resolution

1. `cmd/createcode/main.go` (merge 5, `unit/diag`).
   `unit/i18n` set `uiLang = resolveLangFlag(...)` before a no-argument
   `doctorCmd()`; `unit/diag` changed `doctorCmd` to take `(--json, --cwd)`
   arguments. Kept both: `uiLang` is still resolved from `--lang`, and
   `doctorCmd(os.Args[2:])` receives the arguments. `--lang` / `--lang=CODE`
   are accepted (and skipped) by `doctorCmd` so the global flag continues to
   work for `doctor`; the usage string documents it.
2. `cmd/createcode/main.go` (merge 6, `unit/wiring`).
   `unit/i18n` translated the missing-prompt usage error; `unit/wiring` added
   `[--image FILE]` to that usage string. Kept the i18n lookup and added
   `[--image FILE]` to both `internal/i18n/locales/en.json` and
   `internal/i18n/locales/ja.json`.

No conflict silently dropped either side. After each resolution:
`gofmt` clean, `go build ./...` = 0, `go vet ./...` = 0.

## Integration fixes

1. `25ba24c` - share route/OpenAPI drift.
   The merged `unit/share` handlers registered in the serve mux but were
   missing from `internal/apiroutes/definitions`, so
   `TestRouteTableMatchesRegistration` failed. Added:

   - `GET, POST /api/v1/shares`
   - `DELETE /api/v1/shares/{token}`
   - `GET /share/{token}` (public)

   Regenerated `docs/openapi.json` with `go run ./cmd/openapi-gen`
   (155 paths / 192 operations).
2. `12650b9` - timing flake in `parallel_test.go` (test-only change).
   `TestParallelIndependentBuildsPreserveQualityAndReduceElapsedTime`
   asserted wall-clock speedup. Under full-suite load the two runs measured
   1.953s vs 1.933s and failed, while the same test passed alone at 1.05x;
   fixed overhead dominates the 40ms provider delay. Replaced the wall-clock
   assertion with a deterministic check that provider requests overlap
   (`max in-flight` = 1 sequential vs 2 parallel), keeping the elapsed time
   in the log only. The test passed 3/3 alone and in the full suite.

## UI restore verification

After merges 1 and 2, and after every later merge, the following was empty:

```
git diff --stat origin/master -- desktop docs/createcode-ui-acceptance-2026-10.md
```

The explicit `git checkout origin/master -- desktop
docs/createcode-ui-acceptance-2026-10.md` before final verification was a
no-op; the diff remained empty. No desktop/UI change entered this branch.

## Final verification (on `12650b9`, clean tree)

| Command | Result |
|---------|--------|
| `go vet ./...` | exit 0 |
| `go test ./internal/... -count=1 -timeout=1800s` | ok |
| `go test ./cmd/createcode -count=1 -timeout=1800s` | ok (199.5s) |
| `go run ./cmd/ci` | result: passed (all 4 jobs) |
| `git diff --stat origin/master -- desktop docs/createcode-ui-acceptance-2026-10.md` | empty |
| `git diff --check` | empty |
| CI `gofmt` step | 0 unformatted |

CI jobs: go passed (1070.15s), desktop passed (66.86s), frontend passed
(78.17s), safety passed (85.53s). Report: `ci-report.json`, `commit` =
`12650b923bc6580bc651d0a0761da8fdb8e1786e`, `dirty` = false,
`result` = `passed`.

Range before this evidence file: 7 merge commits + 2 fix commits, 75 files
changed, +8538 / -58 against `origin/master`.

## Unresolved / notes

- **sandbox 未統合**: `unit/sandbox` was `6618b21` (= `origin/master`) and
  contained no new commit, so there was nothing to merge. Per instructions it
  is recorded here instead of being merged.
- `unit/share` and `unit/ssh` were based on `1debdf8`, but their merge trees
  did not change `desktop/**` relative to `origin/master`; verification above
  confirms the final tree has no UI diff.
- `docs/openapi.json` is generated; run `go run ./cmd/openapi-gen` after any
  route-table change.
- This evidence file is committed after the CI run above; it changes no Go
  code.
