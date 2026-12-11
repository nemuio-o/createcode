# CreateCode — M6 slice: agents/projects list endpoints

作成: 2026-10-13 / 対象: M6（構成一覧） / ブランチ: `parallel/a`

## 0. 背景

M6 は agents/projects/skills/rules/memory/hooks/mcp/plugins/settings/profiles/tools/models の CRUD。まず
読み取り専用の一覧を serve に載せる。

## 1. 変更（`cmd/createcode/serve.go`）

- `GET /api/v1/agents` → `{items: session.ListAgents}`。
- `GET /api/v1/projects` → `{items: session.ListProjects}`。
- いずれも GET=read scope、エラーは problem+json。

## 2. Non-goals（後続の M6）

- これらリソースの作成/更新/削除 EP、settings/profiles/rules/memory/models 一覧、secret 伏せ。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestAgentsAndProjectsEndpoints`。
