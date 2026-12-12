# CreateCode — T54「作業キュー（常駐ワーカー）」実装計画

作成: 2026-10-12 / リポジトリ: `C:\src\createcode`
対象: 台帳 ID8（作業キュー, F6, P1, partial）

## 0. 背景

`internal/run` に `job` テーブルと `EnqueueJob`/`ClaimJob`/`FinishJob` はあるが、キューを連続で
消化する常駐ワーカーが無く、実行は serve のリクエスト内（インライン）で行われる。T2 の既知の残に
「作業キューは job テーブル＋インライン実行で常駐ワーカーの独立キューは未実装」とある（ID8 partial）。

## 1. 目的

`internal/run.Work` を追加する。queued の job を原子的に claim して 1 件ずつ実行し、キューが空か
`ctx` が終了するまで続ける常駐ワーカー。job は成否に応じて done/failed/cancelled に確定する。

## 2. Non-goals

- `cmd/createcode/main.go` / `serve.go` の常駐起動配線（integrator 所有）。
- 複数ワーカーの明示的な並列度制御（`Work` は複数呼び出しで安全に並行可能。上限は別途 `Limiter`）。
- 再試行・優先度・永続スケジューラ。

## 3. 設計（`internal/run/worker.go`）

- `type JobRunner func(ctx context.Context, j Job) error`。
- `(*Store).Work(ctx, runner) (int, error)`:
  - ループ冒頭で `ctx.Err()` を確認（キャンセル済みは予約せず終了）。
  - `ClaimJob` で最古の queued を running 化。nil ならキュー空で正常終了。
  - claim 直後にキャンセルされていたら job を実行せず `cancelled` に確定して終了。
  - `runner` を実行し、正常なら `done`、エラーなら `failed`（`context.Canceled`/`DeadlineExceeded` は
    `cancelled`）。確定は `context.WithoutCancel` で記録（キャンセル時も状態を残す）。
  - 処理件数を返す。`ClaimJob` が原子的なため複数の `Work` を並行実行しても二重実行しない。

## 4. 変更対象ファイル

- `internal/run/worker.go`（新規）
- `internal/run/worker_test.go`（新規）
- 本計画書

## 5. Check

- `gofmt -l .`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...`
- 追加テスト: `TestWorkDrainsQueue` / `TestWorkEmptyQueue` / `TestWorkMarksFailed` /
  `TestWorkRunnerCancelMarksCancelled` / `TestWorkStopsOnContextCancel`。
- 回帰: `TestJobEnqueueClaimFinish` / `TestClaimJobByID` / `TestFailStaleRunningJobs` 緑。
