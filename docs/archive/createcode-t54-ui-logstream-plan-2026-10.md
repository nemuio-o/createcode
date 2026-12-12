# CreateCode T54 — リアルタイム実行ログ（ID48）

作成: 2026-10-12 / 担当: worker C (parallel/c) / 対象: F3 UI

## 目的
- UI 工程（F3）の追加部品として、`ui` パッケージに **リアルタイム実行ログのストリーム**を
  実装する。
- 台帳 **ID48 リアルタイム実行ログ**（F3, blocked-by-ui-scope）の中核。

## Non-goals
- 実際の run/tool イベント源との配線、SSE/WS トランスポート、TUI 描画。
- `cmd/createcode` の配線（integrator が `serve.go` にマウント）。

## 変更対象
- `ui/logstream.go`（新規）:
  - `LogLevel`（debug/info/warn/error、未知は info に正規化）、`LogEntry`。
  - `LogStream` — 上限付き（既定 1000）リングバッファ。`Append`（採番＋トリム＋ファンアウト、
    購読者は**非ブロッキング**送信で溢れはドロップ）、`Entries`（コピー）、
    `Subscribe`（buffered channel＋cancel で解除・close）、`Close`（全購読解除）。
  - ミューテックスで保護し、cancel/Close と Append を直列化（close 済みチャネルへの送信なし）。
- `ui/ui_test.go`: 追記/トリム/レベル正規化、購読の受信、cancel でチャネル close と
  その後の Append が安全、Close の全解除。
- `docs/createcode-ui-contract.md`: ID48 を追記。

## Check
- `gofmt -l ui`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 全緑。
- 注: Windows の `core.autocrlf=true` チェックアウトでは既存ファイルが CRLF のため
  `gofmt -l .` が既存ファイルを列挙する（LF 前提の CI では空）。新規 `ui/` は LF で clean。
