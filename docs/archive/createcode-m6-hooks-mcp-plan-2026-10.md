# CreateCode — M6 slice: hooks + mcp read endpoints

作成: 2026-10-13 / 対象: M6（hooks/mcp） / ブランチ: `parallel/a`

## 1. 変更

- `internal/hooks`: `Runner.Config()`（pre_tool/post_tool のコピー、nil 安全）を追加。
- `cmd/createcode/serve.go`:
  - `GET /api/v1/hooks[?cwd=]` → `{pre_tool,post_tool}`（`.createcode/hooks.json`）。
  - `GET /api/v1/mcp[?cwd=]` → `{servers:{name:{command,args,envKeys}}}`。**env はキーのみ**で値は返さない
    （秘密の漏洩防止）。
- GET=read scope。

## 2. Non-goals

- hooks/mcp の更新、mcp ツール実行 EP、skills/profiles。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestHooksAndMCPEndpoints`（hooks 1 件・mcp は envKeys を含み値は含まない）。
