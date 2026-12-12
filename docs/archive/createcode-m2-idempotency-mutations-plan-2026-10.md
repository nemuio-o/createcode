# CreateCode — M2 slice: Idempotency-Key on config/lifecycle mutation POSTs

作成: 2026-10-13 / 対象: M2（冪等のアプリ規約・拡張2） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

`requireIdempotencyKey` を以下の変更系 POST に適用（キー欠落は 400 problem+json）:
- `POST /api/v1/workflows`（workflow 保存）
- `POST /api/v1/schedules`（schedule 作成）
- `POST /api/v1/sessions/import`
- `POST /api/v1/sessions/{id}/messages`（追記）
- `POST /api/v1/git/stage` / `POST /api/v1/git/commit`
- `POST /api/v1/backup`
- `POST /api/v1/migrate/apply`

テストは一意キー付き `postIdem` へ置換。action-POST（cancel/approvals/trash purge・restore/notifications read/
reconcile/recovery/duplicate）は対象外。

## 2. Non-goals（後続）

- action-POST への適用可否の最終決定、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
