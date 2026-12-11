# CreateCode — M9 slice: Origin guard (hardening)

作成: 2026-10-13 / 対象: M9（硬化） / ブランチ: `parallel/a`

## 0. 背景

M9 は CORS/Origin 検査等の硬化。ローカル API への cross-site リクエスト（CSRF/DNS rebinding）を防ぐ。

## 1. 変更（`cmd/createcode/serve.go`）

- `originGuard` ミドルウェアを最外（`requestID` の内側）に追加。`Origin` ヘッダがある場合、リクエストの Host
  と同一、または loopback（`127.0.0.1`/`localhost`/`::1`）以外は **403 problem+json**。`Origin` 無し
  （CLI/curl）は許可。

## 2. Non-goals（後続の M9）

- レート制限の調整、`/ui` cookie 認証、監査 actor 仕上げ、ui-contract.md 更新。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestOriginGuard`（外部 Origin 403・loopback 200・Origin 無し 200）。
