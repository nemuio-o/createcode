# CreateCode — T53「中断・キャンセル（プロセス間 stop request）」実装計画

作成: 2026-10-12 / リポジトリ: `C:\src\createcode`
対象: 台帳 ID6（中断・キャンセル, F0, P0, MVP必須, partial）

## 0. 背景

キャンセルは `run.LiveRegistry`（プロセス内の run→CancelFunc）に依存し、`stop` が別プロセス
（serve 以外）から実行中の run に効かない。T2 の既知の残として「CLI `stop` は同プロセス同期実行のため
実質 serve `/cancel` 経由のみ有効」とある（ID6 partial）。

## 1. 目的

run 台帳にプロセス間で共有できる stop request を追加する。別プロセスから run を指定して停止要求を
記録でき、実行側はそれをポーリングして自前の context をキャンセルできる。

## 2. Non-goals

- `cmd/createcode/main.go` / `serve.go` の `stop` コマンドと実行ループのポーリング配線（integrator 所有）。
- 強制終了（SIGKILL 相当）。要求は協調的キャンセル。
- run 状態機械の変更（stop request は run の status を直接変えない）。

## 3. 設計（`internal/run/stop.go`）

- `run_stop(run_id PRIMARY KEY, requested_at)` テーブルを追加（`migrate` の schema に追加）。
- `(*Store).RequestStop(ctx, runID) error`: 停止要求を記録（`INSERT OR REPLACE`、冪等）。
- `(*Store).RequestStopSession(ctx, sessionID) (int, error)`: そのセッションの **status=running** の run を
  一括でフラグし件数を返す（`INSERT ... SELECT`）。
- `(*Store).StopRequested(ctx, runID) (bool, error)`。
- `(*Store).ClearStop(ctx, runID) error`。`Finish` が同一トランザクションで stop request を削除し、
  終了済み run に要求が残らないようにする。

## 4. 変更対象ファイル

- `internal/run/run.go`（schema に `run_stop`、`Finish` で削除）
- `internal/run/stop.go`（新規）
- `internal/run/stop_test.go`（新規）
- 本計画書

## 5. Check

- `gofmt -l .`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...`
- 追加テスト: `TestRequestStopAndQuery` / `TestRequestStopSession` / `TestFinishClearsStopRequest`。
- 回帰: 既存 `run` テスト緑。
