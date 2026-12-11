# CreateCode — M2 slice 2: serve cross-cutting middleware (auth, X-Request-Id, problem+json)

作成: 2026-10-13 / 対象: M2（API 基盤の横断要件） / ブランチ: `parallel/a`

## 0. 背景

M2 は `/api` 置換・**全認証**・problem+json・X-Request-Id 等を担う。現状 `serve.go` は build 系プロンプト
のみトークン確認し、read 系 EP は無認証。本スライスは横断部分を先に整える（依存安全・加算的）。

## 1. 変更（`cmd/createcode/serve.go`）

- `handler()` を `s.requestID(s.authorize(mux))` でラップ。
- `requestID`: `X-Request-Id` をエコー、無ければ生成（response ヘッダに必ず付与）。
- `authorize`: **トークン設定時は `/health` 以外の全 EP で Bearer 必須**（`crypto/subtle` の定数時間比較）。
  未設定（ローカル既定）は従来どおりオープン。失敗は `problem+json` 401。
- `writeProblem`（RFC7807 風 problem+json）と `newRequestID` を追加。
- トークン源を統一: `CREATECODE_SERVE_TOKEN` → 無ければ旧 `CREATECODE_TOKEN`。

## 2. Non-goals（後続の M2 スライス）

- `/api` プレフィックスへの置換と旧 EP 削除、バージョン確定。
- problem+json を全ハンドラのエラー応答へ全面適用（本スライスは 401 のみ）。
- 冪等キー・LRO。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `TestServeAuthRequiredWhenTokenSet` / `TestServeOpenWithoutToken` /
  `TestServeHealthExemptFromAuth` / `TestServeRequestIDEcho`。既存 `serve_test.go` 緑（トークン未設定＝従来挙動）。
