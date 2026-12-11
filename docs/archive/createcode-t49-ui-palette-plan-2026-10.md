# CreateCode T49 — キーボードショートカット・コマンドパレット（ID131）

作成: 2026-10-12 / 担当: worker C (parallel/c) / 対象: F3 UI

## 目的
- UI 工程（F3）の追加部品として、`ui` パッケージに **コマンドパレット/キーバインド**の
  モデルを実装する。
- 台帳 **ID131 キーボードショートカット・コマンドパレット**（F3, blocked-by-ui-scope）の中核。

## Non-goals
- 実際のキー入力捕捉/描画、ユーザー設定ファイルからの読み込み。TUI 本体。
- `cmd/createcode` の配線（integrator が `serve.go` にマウント）。

## 変更対象
- `ui/palette.go`（新規）:
  - `Command{Name,Title,Keys}`。
  - `BuildPalette(cmds)` — name 非空/一意、keys 一意（大小無視）を検証して索引化。
  - `Palette.Search(query)` — title/name への大小無視**部分列マッチ**、連続一致と前方一致を
    高スコア化、同点は title 昇順で決定的。空 query は全件を元順で返す。
  - `Palette.Shortcut(keys)` — キーバインド解決（大小無視）。
- `ui/ui_test.go`: 構築エラー（空/重複 name、重複 keys）、ショートカット解決、検索の
  ランキング/部分一致/全件/不一致。
- `docs/createcode-ui-contract.md`: ID131 を追記。

## Check
- `gofmt -l ui`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 全緑。
- 注: Windows の `core.autocrlf=true` チェックアウトでは既存ファイルが CRLF のため
  `gofmt -l .` が既存ファイルを列挙する（LF 前提の CI では空）。新規 `ui/` は LF で clean。
