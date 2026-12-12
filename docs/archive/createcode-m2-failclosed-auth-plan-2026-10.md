# CreateCode — M2 (v3.1) slice: fail-closed auth

作成: 2026-10-13 / 対象: M2（認証） / ブランチ: `parallel/a`

## 0. 背景

v3.1: 正 `CREATECODE_SERVE_TOKEN`（`CREATECODE_TOKEN` は別名）、**全 EP fail-closed**、loopback 例外なし、
欠落=401+`WWW-Authenticate`。従来はトークン未設定時にオープンで、read 系 EP が無認証だった（レビュー P1）。

## 1. 変更（`cmd/createcode/serve.go`）

- `serveCmd`: トークン未設定なら**起動を拒否**（`CREATECODE_SERVE_TOKEN` か `CREATECODE_TOKEN` を要求）。
  → 実運用で無認証 serve ができない（fail-closed）。
- `authorize`: `/health` の例外を撤廃（トークン設定時は全 EP が認証必須）。401 に
  `WWW-Authenticate: Bearer realm="createcode"` を付与。ハンドラ単体（トークン空）はテスト用に素通しのまま。
- テスト更新: `TestServeHealthRequiresAuth`（無トークンで 401／トークンで 200）、401 の
  `WWW-Authenticate` 検証を追加。

## 2. Non-goals（後続）

- scopes（read|write|approve|admin）と 403 `insufficient_scope`、`api_tokens` への seed、レート 429。
- ETag/If-Match、problem+json 全面適用、冪等 422/409、`AdmitRun` の HTTP 実配線。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
