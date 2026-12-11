# CreateCode — M9 slice: `/ui` cookie auth

> **Superseded (2026-10-31)**: the legacy SSR was deleted on user instruction.
> `POST /api/v1/ui/login`, the `createcode_ui` cookie, the `/ui` page and the
> public-path exemption no longer exist; authentication is bearer-token only.
> Kept as a record of the M9 slice.

作成: 2026-10-13 / 対象: M9（硬化・UI 認証） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `POST /api/v1/ui/login` body `{token}`: 設定トークン（定数時間）または `api_tokens` を照合。成功で
  `createcode_ui` cookie（HttpOnly, SameSite=Strict, Path=/）を設定し 204。失敗 401＋`WWW-Authenticate`。
- `authorize` は Authorization ヘッダ or `createcode_ui` cookie からトークンを解決。`/ui` と
  `/api/v1/ui/login` は公開（ログイン導線）。
- `GET /ui` に最小ログインページ（トークン入力→login）を配信。

## 2. Non-goals

- Desktop fetch-stream（ヘッダ認証）は既存の Authorization で対応済み。ui-contract.md の全面更新は別途。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestUICookieAuth`（/ui 公開・誤トークン 401・cookie 設定・cookie で API 200）。
