# CreateCode — M2 (v3.1) slice: per-subject rate limiting (429)

作成: 2026-10-13 / 対象: M2（レート制限） / ブランチ: `parallel/a`

## 0. 背景

v3.1: レート主体別=429。従来レート制限なし。

## 1. 変更（`cmd/createcode/serve.go`）

- `rateLimiter`（固定窓・subject 別）を追加。`newRateLimiter(limit, window)`、`allow`。
- `server.rate`（既定 600/分）。ミドルウェア `rateLimit` を `authorize` の後・`requireScope` の前に適用。
  超過は **429 problem+json（code=rate_limited）＋ `Retry-After`**。認証済み subject が無い（open）場合は no-op。
- `serveCmd`: 環境変数 `CREATECODE_RATE_LIMIT`（毎分・0 で無効）で上書き。

## 2. Non-goals（後続）

- approve/admin 専用 EP と scope、`/ui` cookie 認証。
- M2b（provider effort + ChatStream）。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestScopeLimit429`（1/分で 2 回目 429＋Retry-After）、`cmd.TestRateLimiterWindow`。
