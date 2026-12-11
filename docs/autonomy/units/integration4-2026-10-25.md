# Non-UI unit integration 4 (2026-10-25)

## Scope

- Worktree: `C:\src\cc-nonui\integration4`, branch `integration/nonui4`
- Base: `origin/master` = `046fcdc`
- Toolchain: Go 1.27.0, Windows x64
- Constraint: `desktop/**` and `docs/createcode-ui-acceptance-2026-10.md`
  kept identical to `origin/master`.

## Merge order and results

Every merge used `git merge --no-ff <branch>` in the prescribed order.
The tree was clean before each merge.

| # | Branch | Tip | Merge commit | Conflicts | Build |
|---|--------|-----|--------------|-----------|-------|
| 1 | `unit/filetree` | `214e853` | `00a438f` | none | 0 |
| 2 | `unit/secfix` | `3d62ddb` | `1843854` | none | 0 |

Both merges auto-merged. No conflict resolution was required:

- `cmd/createcode/serve.go`, `internal/apiroutes/routes.go`, and
  `cmd/openapi-gen/main.go`: filetree additions merged alongside the existing
  master content.
- `docs/openapi.json`: filetree's generated spec merged with master; there was
  no textual conflict.
- `internal/config/config.go`: secfix only (`trustedBaseURL` loopback is no
  longer implicitly trusted for project config; `KeyEnvAllowed` CREATECODE
  exception). This file was not touched by filetree.

After each merge `go build ./...` was 0. After the second merge
`go vet ./...` was 0.

## OpenAPI regeneration

Ran `go run ./cmd/openapi-gen` after both merges. Output:
`wrote docs/openapi.json (160 paths, 200 operations)`. The regenerated file
was byte-identical in Git terms to the merged file (same blob
`aedf4d0b`), so the working copy was restored to avoid line-ending churn.
`go test ./cmd/createcode -run TestOpenAPI -count=1` passed, including
`TestOpenAPISync`.

## Final verification (on `1843854`, clean tree)

| Command | Result |
|---------|--------|
| `go vet ./...` | exit 0 |
| `go test ./internal/... -count=1 -timeout=1800s` | ok (green run) |
| `go test ./cmd/createcode -count=1 -timeout=1800s` | ok (168.6s) |
| `go run ./cmd/ci` | result: passed (all 4 jobs) |
| `git diff --stat origin/master -- desktop docs/createcode-ui-acceptance-2026-10.md` | empty |
| `git diff --check` | empty |
| CI `gofmt` step | exit 0 |

CI jobs: go passed (694.33s), desktop passed (39.76s), frontend passed
(67.07s), safety passed (51.84s). Report: `ci-report.json`,
`commit` = `18438547fcc90f25c726911aa9a965fb23a8a837`, `dirty` = false,
`result` = `passed`.

## Flaky process-kill tests

The first full `go test ./internal/...` runs flaked in different Windows
process-kill tests, each unrelated to this integration (those packages are
untouched by filetree/secfix):

1. `internal/run` `TestQueueChildProcessStopClassifiesBothRecords`
   (`exit status 128` from `taskkill`).
2. `internal/sandbox` `TestKillOnCloseKillsChildTree`
   (`parse pid: ... parsing "": invalid syntax`).
3. `internal/agent` `TestProcessStopLeavesUnknownIntentWithoutReplay`
   (`TerminateProcess: Access is denied`).

Each test passed standalone, all three passed 5x standalone on an
`origin/master` worktree, and the fourth full internal run was green.

## Unresolved / notes

- None. Both target features are merged and the OpenAPI route table is in sync.
- `docs/openapi.json` is generated; run `go run ./cmd/openapi-gen` after any
  route-table change.
- This evidence file is committed after the CI run above; it changes no Go
  code.
