# CreateCode — M5 slice: diff-comment endpoints

作成: 2026-10-13 / 対象: M5（comments） / ブランチ: `parallel/a`

## 0. 背景

M5 に comments EP がある。既存の `session` diff コメントストア（ID37 実装）を API 化する。

## 1. 変更（`cmd/createcode/serve.go`）

- `GET  /api/v1/sessions/{id}/comments[?file=]` → `{items}`。
- `POST /api/v1/sessions/{id}/comments` → body `{file,line,side,author,body}`。file/body 必須（400）。
  成功 201 `{id}`。
- `DELETE /api/v1/sessions/{id}/comments/{cid}` → 成功 204、不在/二重削除 404
  （`session.ErrMessageNotFound`）。
- メソッド不許可は 405 problem+json。

## 2. Non-goals（後続の M5）

- checkpoints/verify EP、fs read/write と If-Match(412)、git stage/commit。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestDiffCommentEndpoints`（201/一覧/204/404/400）。
