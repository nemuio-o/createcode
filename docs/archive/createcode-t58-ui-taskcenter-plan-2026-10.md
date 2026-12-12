# CreateCode T58 — タスクセンター・通知履歴（ID129）

作成: 2026-10-12 / 担当: worker C (parallel/c) / 対象: UI

## 目的
- UI 層の追加部品として、`ui` パッケージの通知モデルに **タスクセンター/通知履歴**の機能を
  追加する（重大度フィルタ・未読一覧・永続化・一覧描画）。
- 台帳 **ID129 タスクセンター・通知履歴**（blocked-by-ui-scope）。

## Non-goals
- 実際のイベント源（run/schedule）との配線、トースト描画、TUI 本体。
- `cmd/createcode` の配線（integrator が `serve.go` にマウント）。

## 変更対象
- `ui/notify.go`（追記）:
  - `Notices.Filter(kind)`（未知は info に正規化） / `Notices.UnreadList()`（コピー）。
  - `NoticeFile(root)` = `<root>/.createcode/notifications.json`、`LoadNotices`（欠落は空・
    エラーなし／破損はエラー）、`SaveNotices`（read 状態を含む JSON）。
  - `RenderNoticeList(list)` — 空は "No notifications"、各件は `RenderNotice`（エスケープ）。
- `ui/ui_test.go`: Filter/UnreadList、Save/Load ラウンドトリップ（ID 連番の継続含む）、欠落、
  RenderNoticeList の空/エスケープ。
- `docs/createcode-ui-contract.md`: ID129 を追記。

## Check
- `gofmt -l ui`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 全緑。
- 注: Windows の `core.autocrlf=true` チェックアウトでは既存ファイルが CRLF のため
  `gofmt -l .` が既存ファイルを列挙する（LF 前提の CI では空）。新規 `ui/` は LF で clean。
