# CreateCode T57 — 画面操作の安全境界・プライバシー保護（ID112）

作成: 2026-10-12 / 担当: worker C (parallel/c) / 対象: F8 UI

## 目的
- F8（デスクトップ画面操作）のうち、**安全境界・プライバシー保護の層だけ**を `ui` パッケージに
  実装する。台帳 **ID112 画面操作の安全境界・プライバシー保護**（F8）。
- ID105（実際の画面キャプチャ／OS マウス・キーボード操作）は独立設計レビュー待ちのため
  引き続き **未実装**。本層は OS を呼ばず、許可判定のみを行う（既定 deny で不活性）。

## Non-goals
- OS のキャプチャ/入力送出（ID105）。独立設計レビューの承認後に着手。
- `cmd/createcode` の配線、TUI 描画。

## 変更対象
- `ui/screenpolicy.go`（新規）:
  - `ScreenAction`（capture/move/click/type/key）、`Rect`（リダクト領域）。
  - `ScreenPolicy`（**既定 deny**）。`Enable`/`Disable`、`DenyApp`/`AllowApp`（大小無視）、
    `Pause`/`Resume`/`Paused`、`SetRedactions`/`Redactions`（コピー）。
  - `Check(ScreenRequest) Decision` — fail-closed: pause→拒否、未 Enable→拒否、
    拒否 app→拒否、**入力系は未確認なら Confirm 要求**、それ以外 Allow。
- `ui/ui_test.go`: 既定 deny、Enable で許可、入力の確認必須、app 拒否/解除、pause/resume、
  redaction のコピー性。
- `docs/createcode-ui-contract.md`: §4 に安全境界層の実装を追記。

## Check
- `gofmt -l ui`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 全緑。
- 注: Windows の `core.autocrlf=true` チェックアウトでは既存ファイルが CRLF のため
  `gofmt -l .` が既存ファイルを列挙する（LF 前提の CI では空）。新規 `ui/` は LF で clean。
