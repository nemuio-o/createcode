# integration10: 台帳・ライセンス・最終検証を master へ

- 作業ブランチ: `integration/nonui10`
- 基点: `origin/master` = `533258f`
- マージ順:
  1. `unit/ledger3` (`9c8c30c`) → merge `f87a5aa`
  2. `unit/liccheck` (`f58b52a`) → merge `be33eaa`
  3. `unit/finalverify` (`570d0c0`) → merge `33b03c3`
- push 先: `master`
- push hash: なし (最終ゲート未達のため push せず)

## 競合と解消

- 競合なし。3 ブランチとも `ort` で自動マージ。
- `cmd/createcode/serve.go` は `authState` ミドルウェアの追加のみで、
  既存のルート登録 (`registerRoutes`) には変更なし。
- docs の既存見出し・表は維持。

## マージ後の確認

- 各マージ後に `go build ./...`: exit 0
- 競合解消なしのため `gofmt` 正規化は未実施
- マージコミット: `f87a5aa`, `be33eaa`, `33b03c3`

## 最終ゲート

| ゲート | 結果 |
| --- | --- |
| `go vet ./...` | exit 0 |
| `go test ./internal/... -count=1 -timeout=1800s` | ok (全パッケージ) |
| `go test ./cmd/createcode -count=1 -timeout=1800s` | ok (201.035s) |
| `node scripts/check-licenses.mjs` | exit 0 (OK, no AGPL/GPL) |
| `go run ./cmd/ci` | failed (2 回) |
| `git diff --stat origin/master -- desktop docs/createcode-ui-acceptance-2026-10.md` | 空 |
| `git diff --check` | 空 |

## CI 失敗の内訳

1 回目 (`commit 33b03c3`):
- `internal/run` `TestQueueChildProcessStopClassifiesBothRecords`:
  `exit status 128`
- `internal/terminal` `TestConPTYNaturalExit`:
  `natural exit still marked running`

2 回目 (同一 commit):
- `internal/agent` `TestProcessStopLeavesUnknownIntentWithoutReplay`:
  `TerminateProcess: Access is denied.` / `exit status 128`

いずれも単体再実行では PASS (Windows プロセス終了系の flaky)。
ただし `go run ./cmd/ci` は 2 回とも failed のため、CI ゲートは未達。

## 未解決

- `go run ./cmd/ci` の Windows プロセス終了系テストが並列実行時に
  flaky (`internal/run`, `internal/terminal`, `internal/agent`)。
- 上記のため `master` への push は実施していない。
