# CreateCode — M8 slice: models refresh endpoint

作成: 2026-10-13 / 対象: M8（models） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `POST /api/v1/models/refresh` → 解決済み base URL のプロバイダに `/models` を問い合わせ（`model.FetchIDs`）て
  `{ids}` を返す。失敗は 502 problem+json。状態を変えないため Idempotency-Key は不要。

## 2. Non-goals

- モデル一覧の永続化、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestModelsRefreshEndpoint`（スタブ /models で 2 id）。
