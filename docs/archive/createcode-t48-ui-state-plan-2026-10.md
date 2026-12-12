# CreateCode T48 — ウィンドウ・タブ状態の復元（ID135）

作成: 2026-10-12 / 担当: worker C (parallel/c) / 対象: F3 UI

## 目的
- UI 工程（F3）の追加部品として、`ui` パッケージに **ウィンドウ/タブ配置の永続化・復元**を
  実装する。
- 台帳 **ID135 ウィンドウ・タブ状態の復元**（F3, blocked-by-ui-scope）のバックエンド中核。

## Non-goals
- 実際のウィンドウ管理/描画、タブのドラッグ操作。複数プロジェクト横断の状態。
- `cmd/createcode` の配線（integrator が `serve.go` にマウント）。

## 変更対象
- `ui/state.go`（新規）:
  - `StateFile(root)` = `<root>/.createcode/ui-state.json`。
  - `Layout{Windows,UpdatedAt}` / `Window{ID,ActiveTab,Tabs}` / `Tab{SessionID,Title}`。
  - `Layout.Validate()` — window id の非空/重複、`ActiveTab` の範囲（タブ 0 件は 0 のみ）を検証。
  - `LoadLayout(root)` — 欠落は空 Layout・エラーなし、破損はエラー。
  - `SaveLayout(root,l)` — 検証＋`UpdatedAt` 未設定ならスタンプ＋**原子的書込**（temp→rename）。
- `ui/ui_test.go`: ラウンドトリップ/パス、欠落/破損、Validate 各不正値と Save の拒否。
- `docs/createcode-ui-contract.md`: ID135 を追記。

## Check
- `gofmt -l ui`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 全緑。
- 注: Windows の `core.autocrlf=true` チェックアウトでは既存ファイルが CRLF のため
  `gofmt -l .` が既存ファイルを列挙する（LF 前提の CI では空）。新規 `ui/` は LF で clean。
