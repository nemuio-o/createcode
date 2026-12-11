# CreateCode T66 — 音声指示の入力制御（ID92）

作成: 2026-10-12 / 担当: worker C (parallel/c) / 対象: UI

## 目的
- UI 層の追加部品として、`ui` パッケージに **音声指示の push-to-talk 状態機械**を実装する。
- 台帳 **ID92 音声指示**（planned）の UI 側中核。

## Non-goals
- 実際の録音（マイク）と STT API 呼び出し（呼び出し側 / `internal/provider` 系が担当）。
- `cmd/createcode` の配線（integrator が `serve.go` にマウント）。

## 変更対象
- `ui/voice.go`（新規）:
  - `VoiceState`（idle/recording/transcribing/error）。
  - `VoiceController`（`maxDur` 既定 60s、**時刻注入**で決定的）。
    - `Start(now)`（idle/error からのみ）、`Tick(now)`（最大長で自動停止）、`Stop(now)`
      （記録を transcribing へ）、`Deliver(text,err)`（成功で idle＋transcript 保持／失敗で
      error＋メッセージ保持）、`Reset`。
    - `State`/`Elapsed`/`Transcript`/`Error`。
  - `VoiceLabel(state)` — 表示文言。
- `ui/ui_test.go`: 一連の遷移（二重 Start 拒否、Tick/Stop、Deliver）、自動停止と cap、エラー→
  再開→Reset、idle 中の Deliver 拒否、既定値、ラベル。
- `docs/createcode-ui-contract.md`: ID92 を追記。

## Check
- `gofmt -l ui`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 全緑。
- 注: Windows の `core.autocrlf=true` チェックアウトでは既存ファイルが CRLF のため
  `gofmt -l .` が既存ファイルを列挙する（LF 前提の CI では空）。新規 `ui/` は LF で clean。
