# CreateCode — M8 slice: workflows read endpoints

作成: 2026-10-13 / 対象: M8（workflows） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `GET /api/v1/workflows[?cwd=]` → `{items: workflow.List}`（名前一覧）。
- `GET /api/v1/workflows/{name}[?cwd=]` → workflow 定義、不在 404。
- ルートは `workspaceRoot(r)`（cwd クエリ or サーバ cwd）。GET=read scope。

## 2. Non-goals

- workflow の保存/削除/実行 EP、templates、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestWorkflowEndpoints`（一覧 1 件・定義取得・不在 404）。
