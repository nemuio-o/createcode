# CreateCode T56 — コードエディターのビューポート（ID34）

作成: 2026-10-12 / 担当: worker C (parallel/c) / 対象: F3 UI

## 目的
- UI 工程（F3）の追加部品として、`ui` パッケージに **コードエディターのビューポート**を
  実装する（スクロール窓・行番号・ハイライト表示）。
- 台帳 **ID34 コードエディター**（F3, blocked-by-ui-scope）の表示系中核。

## Non-goals
- カーソル移動/編集操作（`ui.Editor`・`ui.LineEditor` が担当）、ファイル I/O、TUI 描画。
- `cmd/createcode` の配線（integrator が `serve.go` にマウント）。

## 変更対象
- `ui/viewport.go`（新規）:
  - `Viewport`（固定高の行窓）。`NewViewport(content, height)`（既定 24）。
  - `Set`/`SetHeight`/`LineCount`/`Height`/`Top`、`ScrollBy`/`ScrollTo`（クランプ）、`Visible`。
  - `Render(lang)` — 行番号ガター＋`ui.Highlight` 済みの `<pre>`（content はエスケープ）。
- `ui/ui_test.go`: Visible/高さ、ScrollBy/ScrollTo のクランプ、Set/SetHeight の再クランプ、
  Render の行番号・ハイライト・XSS エスケープ。
- `docs/createcode-ui-contract.md`: ID34 を追記。

## Check
- `gofmt -l ui`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 全緑。
- 注: Windows の `core.autocrlf=true` チェックアウトでは既存ファイルが CRLF のため
  `gofmt -l .` が既存ファイルを列挙する（LF 前提の CI では空）。新規 `ui/` は LF で clean。
