# CreateCode — M7 slice: append messages endpoint

作成: 2026-10-13 / 対象: M7（messages） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `POST /api/v1/sessions/{id}/messages` body `{messages:[{role,content}]}` → `AppendMessages`。
  成功 201 `{appended}`。空配列/空 content は 400。GET は従来どおり一覧。write scope。

## 2. Non-goals

- メッセージの削除/並べ替え、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 更新テスト: `cmd.TestMessageEditEndpoint` に append 201・件数 3 を追加。
