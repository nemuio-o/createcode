# CreateCode — M7 slice: schedules endpoints

作成: 2026-10-13 / 対象: M7（schedules） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `GET  /api/v1/schedules[?status=]` → `{items: schedule.List}`。
- `POST /api/v1/schedules` body `{sessionID,cwd,prompt,mode,runAt}` → `schedule.Add`（prompt と正の runAt が
  必須、無ければ 400）→ 201 `{id}`。
- GET=read / POST=write scope。

## 2. Non-goals

- schedules の削除/cancel EP、trigger、run-due の API 起動。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestSchedulesEndpoints`（空一覧・201・runAt 欠落 400・一覧 1 件）。
