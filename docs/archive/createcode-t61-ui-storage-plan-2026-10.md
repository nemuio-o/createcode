# CreateCode T61 — ストレージ・キャッシュ管理画面（ID130）

作成: 2026-10-12 / 担当: worker C (parallel/c) / 対象: UI

## 目的
- UI 層の追加部品として、`ui` パッケージに **ストレージ使用量の集計と管理表示**を実装する。
- 台帳 **ID130 ストレージ・キャッシュ管理画面**（partial）。

## Non-goals
- 実際の削除/クリア（`storage`/`purge` コマンドが担当）、ファイルスキャン、TUI 描画。
- `cmd/createcode` の配線（integrator が `serve.go` にマウント）。

## 変更対象
- `ui/storage.go`（新規）:
  - `StorageItem{Name,Bytes}` / `StorageReport`。
  - `Add`（同名は置換）、`Items`（サイズ降順→名前昇順のコピー）、`Total`、`Free(names...)`
    （指定カテゴリの合計。未知は無視）。
  - `HumanBytes(n)` — 2 進単位（B/KB/MB/GB/TB/PB、KB 以上は小数1桁、負値対応）。
- `ui/ui_test.go`: Add/置換/ソート/Total/Free、HumanBytes の各境界と負値。
- `docs/createcode-ui-contract.md`: ID130 を追記。

## Check
- `gofmt -l ui`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 全緑。
- 注: Windows の `core.autocrlf=true` チェックアウトでは既存ファイルが CRLF のため
  `gofmt -l .` が既存ファイルを列挙する（LF 前提の CI では空）。新規 `ui/` は LF で clean。
