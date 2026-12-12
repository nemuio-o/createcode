# CreateCode — M3 slice: events history endpoint

作成: 2026-10-13 / 対象: M3（events） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `GET /api/v1/events/history[?since=&session=&limit=]` → `{items: session.EventsSince}`（非ストリーミングの
  永続イベント照会）。GET=read scope。

## 2. Non-goals

- イベントの削除、集計、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestEventsHistoryEndpoint`（2 件・since で 1 件）。
