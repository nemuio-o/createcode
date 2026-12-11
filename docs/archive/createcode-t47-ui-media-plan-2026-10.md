# CreateCode T47 — メディアプレビュー（ID45）

作成: 2026-10-12 / 担当: worker C (parallel/c) / 対象: F3 UI

## 目的
- UI 工程（F3）の追加部品として、`ui` パッケージに **メディアプレビュー**を実装する。
- 台帳 **ID45 メディアプレビュー**（F3, blocked-by-ui-scope）の中核。

## Non-goals
- 実際のデコード/サムネイル生成。ファイル I/O（ワークスペース境界は tool 側）。TUI 本体。
- `cmd/createcode` の配線（integrator が `serve.go` にマウント）。

## 変更対象
- `ui/media.go`（新規）:
  - `MediaKindOf(name) MediaKind` — 拡張子（大小無視）で image/video/audio/pdf/text/other を判定。
  - `MediaPreview(kind, url, alt) template.HTML` — `<img>`/`<video>`/`<audio>`/`<embed>`/
    リンクを生成。URL は `safeURL`（http/https/mailto/相対のみ）で検証し、URL/alt は
    HTML エスケープ。不正 URL はラベルをエスケープしたテキストのみ。
- `ui/ui_test.go`: 種別判定（大小/拡張子無し/末尾ドット）とプレビュー（各要素/安全 URL/
  alt インジェクション）のテスト。
- `docs/createcode-ui-contract.md`: ID45 を追記。

## Check
- `gofmt -l ui`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 全緑。
- 注: Windows の `core.autocrlf=true` チェックアウトでは既存ファイルが CRLF のため
  `gofmt -l .` が既存ファイルを列挙する（LF 前提の CI では空）。新規 `ui/` は LF で clean。
