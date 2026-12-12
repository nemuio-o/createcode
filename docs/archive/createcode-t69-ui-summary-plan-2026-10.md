# CreateCode T69 — 会話要約の編集（ID71）

作成: 2026-10-12 / 担当: worker C (parallel/c) / 対象: UI

## 目的
- UI 層の追加部品として、`ui` パッケージに **会話要約の編集/pin 管理**を実装する。
- 台帳 **ID71 会話要約の編集**（planned）。

## Non-goals
- 実際の要約生成（`internal/agent` の compaction が担当）、履歴の置換、TUI 描画。
- `cmd/createcode` の配線（integrator が `serve.go` にマウント）。

## 変更対象
- `ui/summary.go`（新規）:
  - `Summary` — `Text`/`Manual`。
  - `SetAuto(text)`（manual 中は適用せず false を返す）、`SetManual(text)`（pin）、
    `ResumeAuto()`（pin 解除、解除したかを返す）。
  - `RenderSummary(s)` — `class="summary[ manual]"` 付きでエスケープ描画。
- `ui/ui_test.go`: 自動反映/上書き、manual pin 後の SetAuto 無視、ResumeAuto→自動再開、
  戻り値、Render のクラス/エスケープ/自動。
- `docs/createcode-ui-contract.md`: ID71 を追記。

## Check
- `gofmt -l ui`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 全緑。
- 注: Windows の `core.autocrlf=true` チェックアウトでは既存ファイルが CRLF のため
  `gofmt -l .` が既存ファイルを列挙する（LF 前提の CI では空）。新規 `ui/` は LF で clean。
