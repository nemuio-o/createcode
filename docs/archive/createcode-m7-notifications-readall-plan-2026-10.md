# CreateCode — M7 slice: notifications mark-all-read endpoint

作成: 2026-10-13 / 対象: M7（notifications） / ブランチ: `parallel/a`

## 1. 変更

- `internal/session/notifications.go`: `MarkAllNotificationsRead(ctx)`（未読を既読化し件数を返す）。
- `cmd/createcode/serve.go`: `POST /api/v1/notifications/read-all` → `{marked:n}`。write scope。

## 2. Non-goals

- 通知の削除、種別フィルタ、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 更新テスト: `cmd.TestNotificationsEndpoint` に read-all で marked=1 を追加。
