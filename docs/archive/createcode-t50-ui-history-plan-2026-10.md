# CreateCode T50 — コマンド履歴（ID49）

作成: 2026-10-12 / 担当: worker C (parallel/c) / 対象: F3 UI

## 目的
- UI 工程（F3）の追加部品として、`ui` パッケージに **端末コマンド履歴**のモデルと永続化を
  実装する。
- 台帳 **ID49 コマンド履歴**（F3, blocked-by-ui-scope）の中核。

## Non-goals
- 実際のキー入力/端末描画。シェル本体の履歴（`tool` 側）との統合。
- `cmd/createcode` の配線（integrator が `serve.go` にマウント）。

## 変更対象
- `ui/history.go`（新規）:
  - `History`（上限付き、古い順）。`NewHistory(limit)`（既定 200）。
  - `Add(cmd)` — 前後空白除去・空行無視・**連続重複の圧縮**・上限超過で古いものを削除。
  - `Up()/Down()` — 履歴ナビ（最古でクランプ、最新の先は空ドラフト行）。
  - `Entries()`（コピー） / `Len()`。
  - `HistoryFile(root)` = `<root>/.createcode/history`、`LoadHistory`（欠落は空・エラーなし）、
    `SaveHistory`（1 行 1 コマンド）。
- `ui/ui_test.go`: 追加の trim/dedup/上限、上下ナビ、保存/復元と欠落、Entries のコピー性。
- `docs/createcode-ui-contract.md`: ID49 を追記。

## Check
- `gofmt -l ui`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 全緑。
- 注: Windows の `core.autocrlf=true` チェックアウトでは既存ファイルが CRLF のため
  `gofmt -l .` が既存ファイルを列挙する（LF 前提の CI では空）。新規 `ui/` は LF で clean。
