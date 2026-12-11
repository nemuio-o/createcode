# CreateCode — M3 slice: SSE keepalive

作成: 2026-10-13 / 対象: M3（events） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `server.keepalive`（既定 15 秒）を追加し、`handleEvents` の select に keepalive ティッカーを追加。
  一定間隔で `: keepalive\n\n` を送出して flush（プロキシのアイドル切断対策）。

## 2. Non-goals

- 多重化（session フィルタ付き購読）、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestEventsKeepalive`（keepalive コメント受信）。
