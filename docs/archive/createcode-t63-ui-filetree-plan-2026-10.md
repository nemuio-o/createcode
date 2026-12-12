# CreateCode T63 — ファイル・フォルダ管理画面（ID126）

作成: 2026-10-12 / 担当: worker C (parallel/c) / 対象: UI

## 目的
- UI 層の追加部品として、`ui` パッケージに **ファイル/フォルダ管理ツリー**のモデルと描画を
  実装する。
- 台帳 **ID126 ファイル・フォルダ管理操作**（planned）。

## Non-goals
- 実際の作成/移動/削除（`tool` 側のファイル操作が担当）、ワークスペース境界の強制。
- `cmd/createcode` の配線（integrator が `serve.go` にマウント）。

## 変更対象
- `ui/filetree.go`（新規）:
  - `FileNode` / `BuildTree(paths)` — 相対パスを正規化（`\`→`/`、`.`/空を除去）し、`..`・
    絶対パス・ドライブ付きは除外。ディレクトリ優先→名前昇順で整列。`Find`/`Count`。
  - `ValidFileName(name)` — 単一セグメント検証（非空、区切り無し、`.`/`..` を拒否）。
  - `RenderTree(node)` — エスケープ済みの入れ子 `<ul>`（`class="dir|file"`, `data-path`）。
- `ui/ui_test.go`: ツリー構築/整列/Find/Count と絶対・`..` 除外、ValidFileName、Render の
  エスケープ。
- `docs/createcode-ui-contract.md`: ID126 を追記。

## Check
- `gofmt -l ui`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 全緑。
- 注: Windows の `core.autocrlf=true` チェックアウトでは既存ファイルが CRLF のため
  `gofmt -l .` が既存ファイルを列挙する（LF 前提の CI では空）。新規 `ui/` は LF で clean。
