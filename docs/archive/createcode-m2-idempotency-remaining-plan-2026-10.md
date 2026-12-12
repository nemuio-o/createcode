# CreateCode — M2 slice: Idempotency-Key on remaining mutating POSTs

作成: 2026-10-13 / 対象: M2（冪等のアプリ規約・完了） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

`requireIdempotencyKey` を残りの変更系 POST に適用（キー欠落は 400 problem+json）:
- `POST /api/v1/sessions/{id}/trash`、`POST /api/v1/trash/purge`、`POST /api/v1/trash/{id}/restore`
- `POST /api/v1/notifications/read-all`、`POST /api/v1/notifications/{id}/read`
- `POST /api/v1/agents/{name}/duplicate`
- `POST /api/v1/reconcile`、`POST /api/v1/recovery`

これで「変更系 POST は Idempotency-Key 必須」を、cancel/approvals（action-POST）と `/ui/login`（公開認証）、
`PUT/PATCH`（If-Match 付き更新）を除く全 POST に適用。テストは一意キー付き `postIdem` へ置換。

## 2. Non-goals

- 破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
