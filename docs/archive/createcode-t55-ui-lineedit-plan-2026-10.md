# CreateCode T55 — 統合ターミナル入力行（ID47）

作成: 2026-10-12 / 担当: worker C (parallel/c) / 対象: F3 UI

## 目的
- UI 工程（F3）の追加部品として、`ui` パッケージに **統合ターミナルの入力行エディタ**を
  実装する。
- 台帳 **ID47 統合ターミナル**（F3, blocked-by-ui-scope）の入力系中核。

## Non-goals
- PTY/プロセス実行、実際のキー捕捉・描画。シェル実行は `tool` 側。TUI 本体。
- `cmd/createcode` の配線（integrator が `serve.go` にマウント）。

## 変更対象
- `ui/lineedit.go`（新規）:
  - `LineEditor`（rune バッファ＋カーソル）。
  - `Insert`/`Backspace`/`Delete`/`Left`/`Right`/`Home`/`End`/`KillToEnd`/`KillToStart`。
  - `Up`/`Down` — `History` 連携。Up 時に現在行をドラフト退避し、最新の先でドラフト復元。
  - `Submit` — 非空行を履歴へ追加してバッファをクリア、行を返す。`Value`/`Cursor`。
- `ui/ui_test.go`: 編集（中間挿入/backspace/delete/移動）、kill、Submit と履歴ナビ/ドラフト復元。
- `docs/createcode-ui-contract.md`: ID47 を追記。

## Check
- `gofmt -l ui`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 全緑。
- 注: Windows の `core.autocrlf=true` チェックアウトでは既存ファイルが CRLF のため
  `gofmt -l .` が既存ファイルを列挙する（LF 前提の CI では空）。新規 `ui/` は LF で clean。
