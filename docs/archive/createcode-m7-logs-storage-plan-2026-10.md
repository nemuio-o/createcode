# CreateCode — M7/M8 slice: logs / usage / storage endpoints

作成: 2026-10-13 / 対象: M7（logs）・M8（storage/usage） / ブランチ: `parallel/a`

## 0. 背景

logs はセッションのメッセージ列、storage/usage は読み取り専用の統計。既存 store API を API 化。

## 1. 変更（`cmd/createcode/serve.go`）

- `GET /api/v1/sessions/{id}/messages` → `{items: session.Messages}`（seq 付き）。
- `GET /api/v1/sessions/{id}/usage` → `{tokensIn,tokensOut}`。
- `GET /api/v1/storage` → `session.StorageStats`。
- いずれも GET=read scope。

## 2. Non-goals（後続）

- notifications/schedules/triggers、export/import/backup/doctor/support-bundle、search、
  M9 硬化（CORS/Origin・`/ui`）。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestSessionLogsUsageStorageEndpoints`（messages 1 件・usage 3/4・storage sessions）。
