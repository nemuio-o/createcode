# CreateCode — M2 slice 5: LRO (async prompt, 202 + Location)

作成: 2026-10-13 / 対象: M2（API 基盤） / ブランチ: `parallel/a`

## 0. 背景

M2 の合格条件「202+Location」。現状 `/api/prompt` は同期実行のみで、長時間処理の非同期受け付けが無い。

## 1. 変更（`cmd/createcode/serve.go`）

- `handlePrompt`: body に `async`（または `?async=1`）を追加。指定時は job を enqueue→claim し、
  `202 Accepted` と `Location: /api/status?job=<id>`、本文 `{jobID, location}` を返して即応答。
- ledger 未構成時は 501 problem+json。
- バックグラウンド `runAsync(jobID, ...)`: セマフォ（`s.wait` の待機上限）を取り `execute` を実行、
  `jobStatusFor` で done/failed/cancelled を記録。busy 時は failed。
- 既存の冪等ミドルウェアにより、同一 `Idempotency-Key` の再送は同じ 202/Location を返す。

## 2. Non-goals（後続）

- `/api/status` の job 詳細フィルタ（`?job=`）対応。
- problem+json の全ハンドラ全面適用。
- M3（EventBus/`/events`）。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `TestAsyncPromptReturns202AndRuns`（202+Location、running→done）/
  `TestAsyncPromptWithoutLedger`（501）。
