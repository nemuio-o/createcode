# CreateCode — M6 slice: agent create/delete endpoints

作成: 2026-10-13 / 対象: M6（agents CRUD） / ブランチ: `parallel/a`

## 0. 背景

M6 は agents の CRUD。既存 `session.CreateAgent/GetAgent/DeleteAgent/ListAgents` を API 化。

## 1. 変更（`cmd/createcode/serve.go`）

- `POST /api/v1/agents` body `{name,model,cwd,mode,system}`（name 必須 400）→ 201 `{id,name}`。
  GET は従来どおり一覧。
- `GET /api/v1/agents/{name}` → agent、不在 404。
- `DELETE /api/v1/agents/{name}` → 204、不在/二重削除 404。
- POST/DELETE=write scope、GET=read scope。

## 2. Non-goals（後続の M6）

- rules/memory/hooks/mcp/plugins/tools の EP、settings 更新、profiles。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestAgentCRUDEndpoints`（201・name 欠落 400・取得・204・二重削除 404）。
