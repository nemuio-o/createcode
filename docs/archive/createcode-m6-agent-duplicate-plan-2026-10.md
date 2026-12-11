# CreateCode — M6 slice: agent duplicate endpoint

作成: 2026-10-13 / 対象: M6（agents） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `POST /api/v1/agents/{name}/duplicate` body `{to}` → `GetAgent` で複製元を取り `CreateAgent` で新規作成。
  成功 201 `{id,name}`、`to` 必須 400、複製元不在 404。write scope。

## 2. Non-goals

- agent の更新（rename/mode 変更）EP、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 更新テスト: `cmd.TestAgentCRUDEndpoints` に duplicate 201＋作成確認を追加。
