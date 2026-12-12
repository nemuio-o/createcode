# CreateCode — M3 slice: session-scoped event multiplexing

作成: 2026-10-13 / 対象: M3（多重化） / ブランチ: `parallel/a`

## 1. 変更

- `internal/core/events.go`: `Event.Session` を追加。`PublishSession`/`PublishAtS`（session 付き publish）。
  `SubscribeFiltered(session, since)`（replay とライブ配信を session で絞る。空は全件）。`Subscription.matches`。
  `Publish`/`PublishAt`/`Subscribe` は session="" へ委譲（後方互換）。
- `cmd/createcode/serve.go`: `emitSession(session,typ,v)`（DB へ session 付きで永続化＋session 付き publish）。
  `emit` は session=""。prompt/cancel(session)/approval は session を付与。
  `handleEvents` は `?session=` で `SubscribeFiltered`＋DB replay を絞る。

## 2. Non-goals

- 複数セッションの同時購読（1 購読=1 フィルタ）、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `core.TestSubscribeFilteredBySession`、`cmd.TestEventsSessionFilter`。
