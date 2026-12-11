# CreateCode — M7 slice: schedule cancel endpoint

作成: 2026-10-13 / 対象: M7（schedules） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `POST /api/v1/schedules/{id}/cancel`: 対象の存在確認後 `schedule.Cancel`。成功 204、不在 404。
  `schedule.Cancel` は RowsAffected を返さないため、先に `List` で存在確認する。

## 2. Non-goals

- trigger、schedule の編集、run-due の API 起動。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 更新テスト: `cmd.TestSchedulesEndpoints` に 204/404 を追加。
