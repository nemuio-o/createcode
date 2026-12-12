# CreateCode — M6 slice: memory + plugins read endpoints

作成: 2026-10-13 / 対象: M6（memory/plugins） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `GET /api/v1/memory[?cwd=]` → `{text}`（`.createcode/memory.md`、不在は空文字）。
- `GET /api/v1/plugins[?cwd=]` → `{items: plugin.Load(root).Tools}`（`.createcode/plugins.json`）。
- ルートは `workspaceRoot(r)`。GET=read scope。

## 2. Non-goals

- memory/plugins の更新、rules/hooks/mcp/skills/profiles の EP、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestMemoryAndPluginsEndpoints`（memory 本文・plugin tool 1 件）。
