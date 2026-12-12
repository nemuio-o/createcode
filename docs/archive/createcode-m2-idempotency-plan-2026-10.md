# CreateCode — M2 slice 3: idempotency keys on POST endpoints

作成: 2026-10-13 / 対象: M2（API 基盤の横断要件） / ブランチ: `parallel/a`

## 0. 背景

M2 の合格条件に「冪等再送」がある。現状 POST は再送ごとに再実行される（`/prompt` は job も二重作成）。

## 1. 変更（`cmd/createcode/serve.go`）

- `idempotencyStore`（mutex map）＋ `captureWriter`（status/body を記録しつつ透過）を追加。
- middleware `idempotency(next)` を `requestID(authorize(idempotency(mux)))` の順で mux に適用。
  - POST かつ `Idempotency-Key` ありのみ対象。既知キーは記録済み status/body を再送（`Idempotent-Replay: true`）。
  - 初回は実行し、status<500（成功・クライアントエラー）を記録。5xx は記録しない。
  - キー無し（他メソッド含む）は素通し（従来挙動）。

## 2. Non-goals（後続の M2 スライス）

- 同時同キーの in-flight 集約（本スライスは完了後の再送を冪等化）。
- `/api` プレフィックス置換・旧 EP 削除・LRO（202+Location）・版管理・problem+json の全面適用。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `TestIdempotentPromptReplay`（同一キーで 1 回だけ実行・同一応答・replay ヘッダ）/
  `TestNoKeyExecutesTwice`（キー無しは毎回実行）。
