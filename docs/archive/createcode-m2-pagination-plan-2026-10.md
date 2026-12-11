# CreateCode — M2 slice 1: pagination primitives in `internal/run`

作成: 2026-10-13 / 対象: M2（API 基盤の横断要件） / ブランチ: `parallel/a`

## 0. 背景

M0/M1 は完了（`internal/core` に run 制御・agent 構築を集約、6 経路を `core.NewAgent` に一本化）。
M2 は `/api` 置換・全認証・problem+json・X-Request-Id・ページング・冪等・LRO・版管理を担う。本スライスは
M2 の中核ではないが依存安全な足場として、**ページング**（M2 の必須要件、対象 `internal/run`）を先に用意する。

## 1. 変更（新規 `internal/run/page.go`）

- `(*Store).ListRunsPage(ctx, limit, offset) ([]Run, error)`:
  `ORDER BY time_created DESC, id DESC`（安定順でページ重複・欠落を防ぐ）。`limit<=0` は 100、負の
  offset は 0。
- `(*Store).ListJobsPage(ctx, status, limit, offset) ([]Job, error)`:
  status フィルタ任意。`ORDER BY created_at, id`。
- 既存 `ListRuns`/`ListJobs` は不変（後方互換）。

## 2. Non-goals（後続の M2 スライス）

- serve.go の `/api` 置換・旧 EP 削除・全認証（`config.AuthEnabled`/`TokenMatches` 配線）。
- problem+json・X-Request-Id・冪等キー・LRO・版管理。
- M3（EventBus/`/events`）。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `TestListRunsPage` / `TestListJobsPage`（窓・順序・status フィルタ・範囲外）。
