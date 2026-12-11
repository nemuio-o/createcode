# CreateCode T59 — 接続状態・オフライン・再接続UI（ID134）

作成: 2026-10-12 / 担当: worker C (parallel/c) / 対象: UI

## 目的
- UI 層の追加部品として、`ui` パッケージに **接続状態モデルと再接続バックオフ**を実装する。
- 台帳 **ID134 接続状態・オフライン・再接続UI**（blocked-by-ui-scope）。

## Non-goals
- 実際のネットワーク I/O、タイマー駆動、トースト/バナー描画、TUI 本体。
- `cmd/createcode` の配線（integrator が `serve.go` にマウント）。

## 変更対象
- `ui/conn.go`（新規）:
  - `ConnState`（disconnected/connecting/online/offline/reconnecting）。
  - `ConnManager` — `Connect`/`Connected`（attempt リセット）/`Lost`/`Reconnect`、`State`/`Attempts`、
    `NextRetry()`（1s から倍々、30s cap、呼ぶ度に attempt 前進）。
  - `ConnLabel(state)` — 表示用の短い文言。
- `ui/ui_test.go`: 状態遷移、バックオフ列（1/2/4/8/16/30…）と cap、`Connected` 後のリセット、
  ラベル（未知は Disconnected）。
- `docs/createcode-ui-contract.md`: ID134 を追記。

## Check
- `gofmt -l ui`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 全緑。
- 注: Windows の `core.autocrlf=true` チェックアウトでは既存ファイルが CRLF のため
  `gofmt -l .` が既存ファイルを列挙する（LF 前提の CI では空）。新規 `ui/` は LF で clean。
