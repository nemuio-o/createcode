# CreateCode T46 — シンタックスハイライト（ID35）

作成: 2026-10-12 / 担当: worker C (parallel/c) / 対象: F3 UI

## 目的
- UI 工程（F3）の追加部品として、`ui` パッケージに **言語別シンタックスハイライタ**を
  実装し、Markdown のフェンス付きコード表示と統合する。
- 台帳 **ID35 シンタックスハイライト**（F3, blocked-by-ui-scope）のレンダリング中核。

## Non-goals
- 完全な字句解析（正規表現/パーサ互換は不要）。TUI/エディタ本体、テーマ切替は別ターン。
- `cmd/createcode` の配線（前ターン同様、integrator が `serve.go` にマウント）。

## 変更対象
- `ui/highlight.go`（新規）: `Highlight(code, lang string) template.HTML`。入力を rune 走査し、
  行コメント・ブロックコメント・文字列・数値・識別子キーワードを `<span class="tok-*">` に包む。
  **必ず各トークンを HTML エスケープ**して出力。対応言語: go / python / javascript(js,ts,jsx,tsx)
  / shell(sh,bash,zsh) / sql / rust / json。未知・空 lang はエスケープのみで返す。
- `ui/markdown.go`: フェンス開き行の言語タグ（`"```go"`）を捕捉し、閉じで `Highlight` を適用。
  lang 無しは従来どおり素のエスケープ（後方互換）。
- `ui/handler.go`: トークン用 CSS を追加。
- `ui/ui_test.go`: Go/エイリアス/未知/エスケープ/フェンス統合のテスト。
- `docs/createcode-ui-contract.md`: ID35 を追記。

## Check
- `gofmt -l ui`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 全緑。
- 注: Windows の `core.autocrlf=true` チェックアウトでは既存ファイルが CRLF のため
  `gofmt -l .` が既存ファイルを列挙する（LF 前提の CI では空）。新規 `ui/` は LF で clean。
