# CreateCode T45 — UI 基盤（Markdown プレビュー / ID44）

作成: 2026-10-12 / 担当: worker C (parallel/c) / 対象: F3 UI

## 目的
- UI 工程（F3）の最初の部品として、`ui` パッケージに **サニタイズ済み Markdown
  レンダラ** と **読み取り専用セッションブラウザ（HTTP ハンドラ）** を実装する。
- 台帳 **ID44 Markdownプレビュー**（F3, blocked-by-ui-scope）のレンダリング中核を用意する。

## Non-goals
- TUI/デスクトップの対話画面、編集・送信・リアルタイム表示（別ターン）。
- `cmd/createcode` の配線（`main.go` は integrator 所有。`serve.go` へのマウントは下記に記す）。

## 変更対象
- `ui/markdown.go`（新規）: `Render(src) template.HTML`。入力全体を HTML エスケープしてから
  自前のタグのみを生成（raw HTML はそのまま表示＝script 注入不可）。対応: 見出し/段落/
  太字/斜体/インラインコード/リンク/フェンス付きコード/引用/箇条書き/番号付きリスト/水平線。
  リンク URL は `http`/`https`/`mailto` と相対のみ許可（`javascript:`/`data:`/`vbscript:` は
  テキスト化してリンクを生成しない）。
- `ui/handler.go`（新規）: `Handler(st *session.Store) http.Handler`。`/` にセッション一覧、
  `/session?id=` にメッセージを Markdown レンダリングして表示。相対リンクのみ使用し、
  root 直下でも prefix 配下でも動作。未知 id は 404、id 欠落は 400。
- `ui/ui_test.go`（新規）: レンダラ（ブロック/コードのエスケープ/raw HTML/XSS/URL 安全性）、
  ハンドラ（一覧・セッション表示・400/404）。
- `docs/createcode-ui-contract.md`: UI 層の着手を追記。

## Check
- `gofmt -l ui`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 全緑。
- 注: Windows の `core.autocrlf=true` チェックアウトでは既存ファイルが CRLF のため
  `gofmt -l .` が既存ファイルを列挙する（LF 前提の CI では空）。新規 `ui/` は LF で clean。

## 統合メモ（integrator 向け）
- `serve` に載せるには `cmd/createcode/serve.go` の `handler()` に 1 行追加:
  `mux.Handle("/ui/", http.StripPrefix("/ui", ui.Handler(s.st)))`（`ui` import も追加）。
  本ブランチでは `main.go` を編集していないため、配線は integrator が行う。
