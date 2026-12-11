# CreateCode — M7 slice: notifications store + endpoints

作成: 2026-10-13 / 対象: M7（notifications） / ブランチ: `parallel/a`

## 1. 変更

- `internal/session/notifications.go`: `CreateNotification`/`ListNotifications(unreadOnly,limit)`/
  `MarkNotificationRead`。
- `cmd/createcode/serve.go`:
  - `GET /api/v1/notifications[?unread=1][&limit=]` → `{items}`（新しい順）。
  - `POST /api/v1/notifications/{id}/read` → 204、未読でない/不在は 404。
  - async 実行が失敗したとき `error` 通知を作成。

## 2. Non-goals

- 通知の配信（SSE へ載せる）、種別の体系化、既読の一括。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `session.TestNotificationsLifecycle`、
  `cmd.TestNotificationsEndpoint`（一覧 1 件・既読 204）。
