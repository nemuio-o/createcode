# CreateCode — M2 (v3.1) slice: token scopes (api_tokens) + 403 insufficient_scope

作成: 2026-10-13 / 対象: M2（認可） / ブランチ: `parallel/a`

## 0. 背景

v3.1: scope は `read|write|approve|admin`。bootstrap admin を `api_tokens` に seed し、全 EP fail-closed。
scope 不足は 403 + `insufficient_scope`。

## 1. 変更

- `internal/session/auth.go`: `SeedAPIToken`（INSERT OR IGNORE）/`LookupAPIToken`（secret_hash, 非失効）/
  `RevokeAPIToken`。
- `cmd/createcode/serve.go`:
  - `serveCmd`: 設定トークンを `sha256` して subject=admin・全 scope で seed。
  - `authorize`: bearer が設定トークン（定数時間）なら admin、それ以外は `api_tokens` を hash 照合し
    subject/scopes を確定（未知は 401）。確定した `authInfo` を context に載せる。
  - `requireScope`: GET=read / POST 等=write を要求。不足は **403 problem+json（code=insufficient_scope）**。
    トークン未設定（テストの open サーバ）は no-op。
  - `writeProblemCode`（code 付き problem+json）を追加。ミドルウェア順は
    `requestID(authorize(requireScope(idempotency(mux))))`。

## 2. Non-goals（後続）

- approve/admin 専用 EP とその scope、レート 429、`/ui` cookie 認証。
- M2b（provider effort + ChatStream）。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `session.TestAPITokenSeedLookupRevoke`、
  `cmd.TestScopeEnforcement`（read GET 可・read POST 403+code・admin 可・未知 401）。
