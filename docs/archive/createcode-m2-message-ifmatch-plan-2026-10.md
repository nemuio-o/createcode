# CreateCode — M2 slice: If-Match on the message edit endpoint

作成: 2026-10-13 / 対象: M2（条件付き更新） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `GET /api/v1/sessions/{id}/messages/{seq}` → 1 メッセージ＋`ETag`（内容の sha256）。不在 404。
- `PATCH|PUT .../messages/{seq}`: `If-Match` 必須（欠落 **428**、不一致 **412**、`*` は許可）。成功は新 `ETag`。

## 2. Non-goals

- action-POST への If-Match、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 更新テスト: `cmd.TestMessageEditEndpoint` に GET ETag・428・412・200 を追加。
