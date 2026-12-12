# CreateCode — M7 slice: errors store + endpoint

作成: 2026-10-13 / 対象: M7（errors） / ブランチ: `parallel/a`

## 1. 変更

- `internal/session/errors.go`: `CreateError`/`ListErrors(session,limit)`（`errors` テーブル）。
- `cmd/createcode/serve.go`: `GET /api/v1/errors[?session=&limit=]` → `{items}`。async 実行失敗時に
  通知に加えて診断エラーも記録。

## 2. Non-goals

- エラーの削除/集計、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `session.TestErrorsLifecycle`、`cmd.TestErrorsEndpoint`。
