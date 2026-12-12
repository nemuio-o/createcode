# CreateCode T65 — 差分へのコメント（ID37）

作成: 2026-10-12 / 担当: worker C (parallel/c) / 対象: UI

## 目的
- UI 層の追加部品として、`ui` パッケージに **差分コメント**のモデルと描画を実装する。
- 台帳 **ID37 差分へのコメント**（planned）。

## Non-goals
- レビューコメントの GitHub 連携（`internal/github` が担当）、差分本体、TUI 描画。
- `cmd/createcode` の配線（integrator が `serve.go` にマウント）。

## 変更対象
- `ui/review.go`（新規）:
  - `ReviewComment{ID,File,Line,Author,Body,Resolved}` / `ReviewComments`。
  - `Add(file,line,author,body)`（file 非空・line>=1・body 非空を検証、一意 ID 採番）。
  - `List`（コピー）、`ForFile`（行→ID 順）、`Open`（未解決）、`Resolve(id)`、`Len`。
  - `RenderComments(list)` — エスケープ済みリスト（`data-file`/`data-line`/`data-resolved`、
    `file:line` アンカー、空状態）。
- `ui/ui_test.go`: Add の検証（空 file/line0/空 body）、一意 ID、ForFile の順序と未知ファイル、
  Resolve/Open、List のコピー性、Render のアンカー/解決/エスケープ/空。
- `docs/createcode-ui-contract.md`: ID37 を追記。

## Check
- `gofmt -l ui`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 全緑。
- 注: Windows の `core.autocrlf=true` チェックアウトでは既存ファイルが CRLF のため
  `gofmt -l .` が既存ファイルを列挙する（LF 前提の CI では空）。新規 `ui/` は LF で clean。
