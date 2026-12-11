# CreateCode — M7 slice: notification delete endpoint

作成: 2026-10-13 / 対象: M7（notifications） / ブランチ: `parallel/a`

## 1. 変更

- `internal/session/notifications.go`: `DeleteNotification(ctx, id)`（ok は存在したか）。
- `cmd/createcode/serve.go`: `DELETE /api/v1/notifications/{id}` → 204、不在/二重削除 404。write scope。

## 2. Non-goals

- 通知の一括削除、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 更新テスト: `cmd.TestNotificationsEndpoint` に delete 204・二重削除 404 を追加。
