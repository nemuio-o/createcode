# CreateCode — M7 slice: message edit endpoint

作成: 2026-10-13 / 対象: M7（logs/summary 編集） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `PATCH|PUT /api/v1/sessions/{id}/messages/{seq}` body `{content}` → メッセージ本文を更新
  （`session.UpdateMessageContent`、ID71）。成功 200 `{seq}`、不在 `ErrMessageNotFound` は 404、不正 seq 400。
  write scope。

## 2. Non-goals

- メッセージの挿入/削除/並べ替え、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestMessageEditEndpoint`（200・反映・404）。
