# CreateCode — M8 slice: opinion endpoint

作成: 2026-10-13 / 対象: M8（opinion） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `POST /api/v1/opinion` body `{models,prompt,system?}` → `{results: opinion.Ask(...)}`。解決済み base URL の
  provider クライアントで各モデルに同一プロンプトを問い合わせる。models と prompt は必須（400）。
  状態を変えないため Idempotency-Key は不要。

## 2. Non-goals

- 実プロバイダでの品質評価（テストは httptest スタブ）、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestOpinionEndpoint`（スタブで 2 モデル分の応答）。
