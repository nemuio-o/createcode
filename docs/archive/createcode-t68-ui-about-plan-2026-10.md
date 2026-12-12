# CreateCode T68 — バージョン情報・更新・リリースノート（ID123）

作成: 2026-10-12 / 担当: worker C (parallel/c) / 対象: UI

## 目的
- UI 層の追加部品として、`ui` パッケージに **バージョン情報/更新確認/リリースノート画面**を
  実装する。
- 台帳 **ID123 アプリ更新・バージョン情報・リリースノート**（planned）。

## Non-goals
- 実際のダウンロード/自己更新、署名検証、ネットワーク取得、TUI 描画。
- `cmd/createcode` の配線（integrator が `serve.go` にマウント）。

## 変更対象
- `ui/about.go`（新規）:
  - `Release{Version,Date,Notes}` / `AboutInfo{Version,Releases}`。
  - `AddRelease`、`Latest`（最高バージョン）、`UpdateAvailable`、`NotesFor`（バージョン一致）、
    `SortedReleases`（新しい順）。
  - `CompareVersions(a,b)` — ドット数値比較（先頭 `v` と `-`/`+` サフィックスは無視）。
  - `RenderAbout` — 更新バナー/最新表示、リリース一覧（エスケープ、空状態）。
- `ui/ui_test.go`: CompareVersions の各境界、Latest/UpdateAvailable/NotesFor/SortedReleases、
  Render の更新有無/エスケープ/空。
- `docs/createcode-ui-contract.md`: ID123 を追記。

## Check
- `gofmt -l ui`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 全緑。
- 注: Windows の `core.autocrlf=true` チェックアウトでは既存ファイルが CRLF のため
  `gofmt -l .` が既存ファイルを列挙する（LF 前提の CI では空）。新規 `ui/` は LF で clean。
