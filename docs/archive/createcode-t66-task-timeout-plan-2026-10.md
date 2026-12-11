# CreateCode — T66「並列調査のタスク単位タイムアウト」実装計画

作成: 2026-10-12 / リポジトリ: `C:\src\createcode`
対象: 台帳 ID25（並列調査, F6, P1, partial）

## 0. 背景

`internal/parallel.Run` はタスクの完了を無期限に待つ。調査タスクがハングすると DAG 全体が止まり、
後続の依存タスクも進まない。タスク単位の時間上限が無い（ID25 partial）。

## 1. 目的

`Options.TaskTimeout` を追加し、各タスクの実行に上限時間を与える。超過したタスクは `failed` として
確定し、**親 context はキャンセルしない**ため他のタスクは継続する。

## 2. Non-goals

- `cmd/createcode/main.go` の `parallel --timeout` 配線（integrator 所有）。
- タスク間で共有する全体デッドライン（呼び出し側の `ctx` で表現）。
- バックオフ・再スケジュール。

## 3. 設計（`internal/parallel/parallel.go`）

- `Options.TaskTimeout time.Duration`（0 = 無効）。
- `launch` の goroutine で、`TaskTimeout>0` のとき `taskCtx = context.WithTimeout(ctx, TaskTimeout)`
  を作り、`runFn` と再試行ループの判定に `taskCtx` を使う（`defer cancel()` で資源解放）。
- タイムアウト時は `err = context.DeadlineExceeded` として返り、親 `ctx.Err()` は nil のため
  `Status=failed`（キャンセルとは区別）。他タスクは影響を受けない。
- 予算停止（`ErrBudgetExceeded`/`ErrBudgetUnknown`）とタイムアウトは再試行しない。

## 4. 変更対象ファイル

- `internal/parallel/parallel.go`
- `internal/parallel/timeout_test.go`（新規）
- 本計画書

## 5. Check

- `gofmt -l .`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...`
- 追加テスト: `TestTaskTimeoutFailsHungTask`（ハングが上限で failed・速やかに戻る）/
  `TestTaskTimeoutIsolatesOthers`（1 タスクのタイムアウトが他を止めない）/
  `TestNoTaskTimeoutByDefault`（既定は無効）。
- 回帰: 既存 `parallel` テスト緑。
