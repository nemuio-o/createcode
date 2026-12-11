# CreateCode — M2 slice: require Idempotency-Key on prompt POST

作成: 2026-10-13 / 対象: M2（冪等のアプリ規約） / ブランチ: `parallel/a`

## 0. 背景

v3.1 のアプリ規約「変更系 POST は `Idempotency-Key` 必須（欠落=400）」。これまでキーは任意だった。

## 1. 変更

- `cmd/createcode/serve.go` の `handlePrompt`: `Idempotency-Key` が無ければ 400 problem+json。冪等 middleware
  は従来どおりキーがある場合のみ replay/422/409。
- テスト更新: `postIdem` ヘルパ（毎回**一意キー**を付与）を追加し、prompt への POST をこれに置換。
  `TestNoKeyExecutesTwice` → `TestPromptRequiresIdempotencyKey`（400・呼ばれない）。直接 `handlePrompt` を
  呼ぶ 2 テストにヘッダを追加。

## 2. Non-goals（後続）

- 他の変更系 POST（sessions/agents/projects/workflows/git/backup 等）への必須化（広範なクライアント規約変更の
  ため別スライスで段階適用）。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
