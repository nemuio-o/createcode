# CreateCode — M7 slice: session delete endpoint

作成: 2026-10-13 / 対象: M7（sessions） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `DELETE /api/v1/sessions/{id}` → `DeleteSession`（連鎖削除）。成功 204、不在 404。write scope。
  `handleSessionItem` を GET/PATCH/DELETE に対応。

## 2. Non-goals

- trash からの復元（un-trash API が store に無い）、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestSessionDeleteEndpoint`（204・二重削除 404）。
