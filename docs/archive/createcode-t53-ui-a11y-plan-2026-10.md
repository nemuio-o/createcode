# CreateCode T53 — アクセシビリティ・キーボード操作（ID110）

作成: 2026-10-12 / 担当: worker C (parallel/c) / 対象: F3 UI

## 目的
- UI 工程（F3）の追加部品として、`ui` パッケージに **キーボードフォーカス順モデル**と
  ARIA 補助を実装する。
- 台帳 **ID110 アクセシビリティ・キーボード操作**（F3, blocked-by-ui-scope）の中核。

## Non-goals
- 実際のキーイベント捕捉/描画、スクリーンリーダ実機検証。TUI 本体。
- `cmd/createcode` の配線（integrator が `serve.go` にマウント）。

## 変更対象
- `ui/a11y.go`（新規）:
  - `Focusable{ID,Role,Label,Disabled,Hidden}` / `FocusRing`。
  - `Next`/`Prev`（Tab/Shift+Tab、無効/非表示をスキップ、ラップ、未フォーカスからは
    Next=先頭・Prev=末尾）、`Current`、`Focus(id)`、`Items`（コピー）。
  - `AriaHidden(bool)` / `AriaLabel(string)`（エスケープ）/ `SkipLink(target,label)`（エスケープ）。
- `ui/ui_test.go`: トラバース（スキップ/ラップ）、初期 Prev、Focus の成否、空リング、
  ARIA/スキップリンクのエスケープ。
- `docs/createcode-ui-contract.md`: ID110 を追記。

## Check
- `gofmt -l ui`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 全緑。
- 注: Windows の `core.autocrlf=true` チェックアウトでは既存ファイルが CRLF のため
  `gofmt -l .` が既存ファイルを列挙する（LF 前提の CI では空）。新規 `ui/` は LF で clean。
