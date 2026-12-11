# Non-UI unit integration — 2026-10-24

## Scope

- Worktree: `C:\src\cc-nonui\integration`, branch `integration/nonui`
- Base: `origin/master` = `1bcb972` (tree identical to the unit branches' merge base `f53891d`)
- Toolchain: Go 1.27.0, Windows x64
- Constraint: UI (`desktop/**`, `desktop/frontend/**`, `docs/createcode-ui-acceptance-2026-10.md`) unchanged.

## Merge order and results

Every merge used `git merge --no-ff <branch> --no-edit`. No merge produced a
content conflict; `go build ./...` returned 0 after every merge.

| # | Branch | Tip | Merge commit | Build |
|---|--------|-----|--------------|-------|
| 1 | `autonomy/goal-loop-hardening-20261023` | `1debdf8` | `513245d` | 0 |
| 2 | `unit/openapi` | `0071cb3` | `6f737d8` | 0 |
| 3 | `unit/lsp` | `dc03ae6` | `b15cea4` | 0 |
| 4 | `unit/askuser` | `6a2b00f` | `efda30f` | 0 |
| 5 | `unit/waitch` | `4488c3f` | `8b1f33f` | 0 |
| 6 | `unit/bgjobs` | `f230501` | `0d235d6` | 0 |
| 7 | `unit/fmt` | `d8474f6` | `78f0aa6` | 0 |
| 8 | `unit/memory` | `c72cf33` | `19b18fa` | 0 |
| 9 | `unit/autocont` | `e77a310` | `93ba70b` | 0 |
| 10 | `unit/rewind` | `0604eaa` | `da6cc3c` | 0 |
| 11 | `unit/mcpres` | `1e20291` | `0ee4672` | 0 |
| 12 | `unit/imgresize` | `276a457` | `b221f2b` | 0 |

`unit/bgjobs` was at `4488c3f` (= `unit/waitch`) when the run started and was
still in progress; its commit `f230501` landed before the merge step, so it was
merged in the prescribed order (6th). No branch was skipped.

## Conflicts

None. All 12 merges were applied without manual conflict resolution, so the
gofmt-after-conflict and vet-after-conflict checks were not triggered
(`go vet ./...` was still run and returned 0).

## Integration fixes

Three defects appeared only after stacking the branches; all are included in
the final tree.

1. `f995a9e` — `cmd/createcode` route table drift.
   `TestRouteTableMatchesRegistration` failed because routes added by the
   stacked units were registered in `registerRoutes()` but missing from
   `internal/apiroutes/definitions`:

   - `POST /mcp` (`unit/mcpres`)
   - `GET /api/v1/questions`, `POST /api/v1/questions/{id}/answer` (`unit/askuser`)
   - `POST /api/v1/sessions/{id}/rewind` (`unit/rewind`)

   Added them to `internal/apiroutes/routes.go` and their operations to
   `cmd/openapi-gen/main.go`, then regenerated `docs/openapi.json`
   (151 paths / 187 operations). `TestRouteTableMatchesRegistration` and
   `TestOpenAPISync` pass.

2. `0ec5d31` — race suite budget.
   `go run ./cmd/ci` failed at `go test -race ./...`: `cmd/createcode` hit Go's
   default 10m per-package timeout (the package passes, measured 664s under
   `-race`). Added `-timeout=1200s` to the race step in `cmd/ci/main.go` and
   `.github/workflows/ci.yml`, matching the budget used by the other gates.

3. `71adff5` — UI scope guard.
   The unit branches were cut from a release-readiness tip that carried five
   desktop UI commits not present on master (`23594cd` Home dashboard,
   `610d84b` pinned sessions, `5df6ac9` composer attachments, `54313db`
   desktop follow-up queue, `281dd0f` command palette/Extensions). Merging
   them brought ~1.5k lines of `desktop/frontend` changes. `desktop/**` was
   restored to `origin/master`; the non-desktop parts of those commits
   (openapi/serve/main/mcp/run work) are retained. `git diff origin/master --
   desktop` is empty and the UI acceptance doc is untouched.

## Final verification (on `71adff5`)

| Command | Result |
|---------|--------|
| `go vet ./...` | exit 0 |
| `go test ./internal/... -count=1 -timeout=1200s` | ok |
| `go test ./cmd/createcode -count=1 -timeout=1200s` | ok (309s) |
| `go run ./cmd/ci -report ...\ci-report-nonui.json` | result: passed (all 4 jobs) |
| `git diff --check origin/master..HEAD` | empty |
| `gofmt` (CI step, line endings normalized) | 0 unformatted |

CI report: `C:\src\cc-nonui\ci-report-nonui.json`, `commit` =
`71adff58a1a157d2f68aa0072abfe96ca82f3a32`, `dirty` = false, `result` =
`passed`.

Final range: 12 merge commits + 61 non-merge commits,
226 files changed, +53645 / −493 against `origin/master`.

## Unresolved / notes

- The five desktop UI commits remain in the merged ancestry even though
  `71adff5` reverts their effect. Re-merging any `unit/*` tip that still
  contains them will reintroduce the `desktop/**` diff; merge those branches
  with the UI tree restored explicitly.
- `docs/openapi.json` is generated; regenerate with
  `go run ./cmd/openapi-gen` after changing the route table.
- This evidence file is committed after the CI run above; it changes no Go
  code.
