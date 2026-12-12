# CreateCode T52 — エディターの基本操作・未保存変更保護（ID127）

作成: 2026-10-12 / 担当: worker C (parallel/c) / 対象: F3 UI

## 目的
- UI 工程（F3）の追加部品として、`ui` パッケージに **テキストバッファ + 未保存変更保護**を
  実装する。
- 台帳 **ID127 エディターの基本操作・未保存変更保護**（F3, blocked-by-ui-scope）の中核。

## Non-goals
- 実際の描画/カーソル/選択、ファイル I/O とワークスペース境界（`tool` 側）。シンタックス
  ハイライトは `ui.Highlight` を再利用（別項目）。
- `cmd/createcode` の配線（integrator が `serve.go` にマウント）。

## 変更対象
- `ui/editor.go`（新規）:
  - `Editor` — `NewEditor(path, initial)`（初期は clean）。
  - `Set`（同一値は no-op、undo 積み・redo 破棄）、`Undo`/`Redo`（上限付き、既定 100）。
  - `Dirty`/`MarkSaved`/`Revert`/`CanClose`/`UnsavedGuard`（未保存時に path を含むエラー）。
  - `Path`/`Value`。
- `ui/ui_test.go`: dirty/MarkSaved/guard、undo/redo（新規編集で redo 破棄含む）、undo 上限と
  同一値 no-op、revert。
- `docs/createcode-ui-contract.md`: ID127 を追記。

## Check
- `gofmt -l ui`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 全緑。
- 注: Windows の `core.autocrlf=true` チェックアウトでは既存ファイルが CRLF のため
  `gofmt -l .` が既存ファイルを列挙する（LF 前提の CI では空）。新規 `ui/` は LF で clean。
