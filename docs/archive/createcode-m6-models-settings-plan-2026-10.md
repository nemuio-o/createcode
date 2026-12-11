# CreateCode — M6 slice: models + redacted settings

作成: 2026-10-13 / 対象: M6（models/settings） / ブランチ: `parallel/a`

## 0. 背景

M6 に models と settings の読み取りがある。secret（API キー・serve トークン）は**伏せる**。

## 1. 変更（`cmd/createcode/serve.go`）

- `GET /api/v1/models` → `{items: model.All()}`（カタログ）。
- `GET /api/v1/settings` → 解決済み設定を返す。secret の実値は含めず、`apiKeySet`/`tokenSet` の bool のみ。
  baseURL/model/profile/maxConcurrency/budgetTokens/budgetSteps/devCommand/devPort/serveAuth。
  いずれも GET=read scope。

## 2. Non-goals（後続の M6）

- settings の更新、profiles/rules/memory/hooks/mcp/plugins/tools の EP。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestModelsAndSettingsEndpoints`（models 非空・settings に `apiKeySet` があり secret 文字列を
  含まない）。
