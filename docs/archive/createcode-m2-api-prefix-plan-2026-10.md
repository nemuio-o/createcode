# CreateCode — M2 slice 4: `/api` prefix + API version

作成: 2026-10-13 / 対象: M2（API 基盤） / ブランチ: `parallel/a`

## 0. 背景

M2 は「`/api` 置換・旧 EP 削除・版管理確定」を含む。現状は `/sessions` `/session` `/prompt` `/inject`
`/cancel` `/status` の旧 EP（プレフィックス無し、利用者ゼロで即消可）。

## 1. 変更（`cmd/createcode/serve.go`）

- 全 EP を `/api/` 配下へ移動: `/api/sessions` `/api/session` `/api/prompt` `/api/inject` `/api/cancel`
  `/api/status`。旧パスは削除（`/health` はルートのまま）。
- `apiVersion = "1"` を追加。`/api/version` が `{version, apiVersion}` を返す。
- `requestID` ミドルウェアで全応答に `X-API-Version: 1` を付与。
- テストを `/api/*` へ更新（`serve_test.go`/`serve_mw_test.go`/`serve_idem_test.go`）。

## 2. Non-goals（後続の M2 スライス）

- LRO（202+Location の非同期実行 EP）。
- problem+json の全ハンドラ全面適用。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `TestServeVersion`（`/api/version` と `X-API-Version`）。既存 serve テストは `/api/*` で緑。
