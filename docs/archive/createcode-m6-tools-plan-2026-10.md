# CreateCode — M6 slice: tools listing endpoint

作成: 2026-10-13 / 対象: M6（tools） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `GET /api/v1/tools[?cwd=]` → `{items:[{name,description}]}`。`tool.DefaultRegistry(ws)` の `.All()` を列挙。
  不正な workspace は 400。GET=read scope。

## 2. Non-goals

- tool の有効/無効切替、権限情報の表示。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestToolsEndpoint`（非空・`bash` を含む）。
