# CreateCode T60 — 診断ログの表示・安全なエクスポート（ID136）

作成: 2026-10-12 / 担当: worker C (parallel/c) / 対象: UI

## 目的
- UI 層の追加部品として、`ui` パッケージに **診断エントリの表示と安全なエクスポート**を実装する。
- 台帳 **ID136 診断ログの表示・安全なエクスポート**（planned）。

## Non-goals
- 診断データの収集（`cmd/createcode/support.go` が担当）、ファイル出力先の管理、TUI 描画。
- `cmd/createcode` の配線（integrator が `serve.go` にマウント）。

## 変更対象
- `ui/diagnostics.go`（新規）:
  - `IsSecretKey(name)` — secret 系キー名（token/secret/password/api_key/authorization/
    credential 等、区切り除去して判定）。
  - `Redact(text)` — 本文中の `Bearer <token>` と secret キーの `key: value` / `key=value` をマスク。
  - `Diagnostics` — `Add`/`Entries`（コピー）/`Export`（値は `Redact`、secret キーは
    `(set)`/`(empty)` に縮約し資格情報を出さない）。
- `ui/ui_test.go`: IsSecretKey の真偽（author/keyboard を誤検出しない）、Redact の各パターンと
  非マスク、Export の secret 非漏洩と Entries のコピー性。
- `docs/createcode-ui-contract.md`: ID136 を追記。

## Check
- `gofmt -l ui`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 全緑。
- 注: Windows の `core.autocrlf=true` チェックアウトでは既存ファイルが CRLF のため
  `gofmt -l .` が既存ファイルを列挙する（LF 前提の CI では空）。新規 `ui/` は LF で clean。
