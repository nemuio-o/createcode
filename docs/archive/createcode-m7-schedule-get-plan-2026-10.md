# CreateCode — M7 slice: schedule get endpoint

作成: 2026-10-13 / 対象: M7（schedules） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `GET /api/v1/schedules/{id}` → 該当 schedule（`schedule.List` から id 一致を返す）。不在 404。
  GET=read scope。

## 2. Non-goals

- schedule の編集/trigger、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 更新テスト: `cmd.TestSchedulesEndpoints` に get 200・不在 404 を追加。
