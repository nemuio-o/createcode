# CreateCode T67 — 拡張機能のライフサイクル・信頼管理（ID132）

作成: 2026-10-12 / 担当: worker C (parallel/c) / 対象: UI

## 目的
- UI 層の追加部品として、`ui` パッケージに **拡張機能のライフサイクルと信頼管理**を実装する。
- 台帳 **ID132 拡張機能のライフサイクル・信頼管理**（planned）。

## Non-goals
- 拡張の実ロード/サンドボックス実行（`internal/plugin` が担当）、署名検証、TUI 描画。
- `cmd/createcode` の配線（integrator が `serve.go` にマウント）。

## 変更対象
- `ui/extensions.go`（新規）:
  - `Extension{Name,Version,Trusted,Enabled,Error}` / `ExtensionRegistry`。
  - **fail-closed**: `Discover`（未信頼/無効で登録、既存は version 更新のみ）、`Trust`/`Untrust`
    （撤回で自動 Disable）、`Enable`（未信頼は拒否）/`Disable`、`SetError`、`Remove`、
    `List`（名前順）/`Active`（有効かつ信頼）、`Get`。未知はエラー。
  - `RenderExtensions(list)` — エスケープ済みリスト（`data-trusted`/`data-enabled`、version、
    error、空状態）。
- `ui/ui_test.go`: 発見時の既定状態、未信頼 Enable 拒否、Trust→Enable、Untrust で無効、
  未知の各操作エラー、version 更新、Remove、Active/List、Render の状態/エスケープ/空。
- `docs/createcode-ui-contract.md`: ID132 を追記。

## Check
- `gofmt -l ui`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 全緑。
- 注: Windows の `core.autocrlf=true` チェックアウトでは既存ファイルが CRLF のため
  `gofmt -l .` が既存ファイルを列挙する（LF 前提の CI では空）。新規 `ui/` は LF で clean。
