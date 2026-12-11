# CreateCode — T63「並列実装のタスク単位リトライ」実装計画

作成: 2026-10-12 / リポジトリ: `C:\src\createcode`
対象: 台帳 ID26（並列実装, F6, P1, partial）

## 0. 背景

`internal/parallel.Run` は 1 タスク 1 回の実行で、一時的な失敗はそのまま `failed` になり、依存後続が
`blocked` になる。エージェント単体には `agent.SetRetries` があるが、並列スケジューラのタスク単位の
再試行が無い（ID26 partial）。

## 1. 目的

`Options.Retries` を追加し、失敗したタスクを指定回数まで再試行できるようにする。予算停止・
キャンセルは再試行せず、usage は試行間で合算する。

## 2. Non-goals

- `cmd/createcode/main.go` の `parallel` フラグ（`--retries`）配線（integrator 所有）。
- worktree の自動マージ・変更突き合わせ（worker B）。
- 指数バックオフ・ジッタ（本項目は即時再試行まで）。

## 3. 設計（`internal/parallel/parallel.go`）

- `Options.Retries int`（既定 0 = 現行挙動）。
- `launch` の goroutine で `runFn` を `Retries+1` 回までループ:
  - 各試行の冒頭で `ctx.Err()` を確認（キャンセルなら中断）。
  - `err == nil` で成功終了。`ErrBudgetExceeded` / `ErrBudgetUnknown` / キャンセルは再試行しない。
  - `tokens` は試行間で合算。事前予約の解放は従来どおり 1 回（`h.held>0` のとき）。
- 成否による `Status` / `BlockReason` の判定は従来ロジックを維持。

## 4. 変更対象ファイル

- `internal/parallel/parallel.go`
- `internal/parallel/retry_test.go`（新規）
- 本計画書

## 5. Check

- `gofmt -l .`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...`
- 追加テスト: `TestRetrySucceedsAfterFailure`（2 回目成功・tokens 合算）/
  `TestRetryExhaustedFails`（上限まで試行し failed）/ `TestNoRetryByDefault`（既定 1 回）/
  `TestRetrySkipsBudgetStops`（予算停止は再試行せず reason=budget）。
- 回帰: 既存 `parallel` テスト緑。
