# CreateCode T51 — 通知（完了/エラー/承認待ち, ID87–89）

作成: 2026-10-12 / 担当: worker C (parallel/c) / 対象: F3 UI

## 目的
- UI 工程（F3）の追加部品として、`ui` パッケージに **通知センター**を実装する。
- 台帳 **ID87 完了通知 / ID88 エラー通知 / ID89 承認待ち通知**（F3, blocked-by-ui-scope）の中核。

## Non-goals
- OS ネイティブ通知/トースト描画、イベント源（schedule/run）との配線。TUI 本体。
- `cmd/createcode` の配線（integrator が `serve.go` にマウント）。

## 変更対象
- `ui/notify.go`（新規）:
  - `Severity`（info/success/error/approval、未知は info に正規化）。
  - `Notice{ID,Kind,Title,Body,CreatedAt,Read}`。
  - `Notices` — `Push`（一意 ID 採番）/`List`（コピー）/`Unread`/`MarkRead`/`MarkAllRead`/`Clear`。
  - `NoticeAria(kind)` — role/live（error・approval は `alert`/`assertive`、他は `status`/`polite`）。
  - `RenderNotice(Notice) template.HTML` — `role`/`aria-live` 付き、title/body はエスケープ。
- `ui/ui_test.go`: Push/未読/MarkRead/MarkAllRead/Clear、severity 正規化と ARIA、描画の
  エスケープと属性、空 body の扱い。
- `docs/createcode-ui-contract.md`: ID87-89 を追記。

## Check
- `gofmt -l ui`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 全緑。
- 注: Windows の `core.autocrlf=true` チェックアウトでは既存ファイルが CRLF のため
  `gofmt -l .` が既存ファイルを列挙する（LF 前提の CI では空）。新規 `ui/` は LF で clean。
