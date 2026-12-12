# CreateCode — M8 slice: templates read endpoints

作成: 2026-10-13 / 対象: M8（templates） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `GET /api/v1/templates[?cwd=]` → `{items: tasktpl.List}`（名前一覧）。
- `GET /api/v1/templates/{name}[?cwd=]` → `{name, body}`（生テンプレート本文）、不在 404。
- ルートは `workspaceRoot(r)`。GET=read scope。

## 2. Non-goals

- テンプレートの保存/削除/変数レンダリング EP、workflow の保存/実行、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestTemplateEndpoints`（一覧 1 件・本文取得・不在 404）。
