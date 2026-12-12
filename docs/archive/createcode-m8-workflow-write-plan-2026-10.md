# CreateCode — M8 slice: workflow save/remove endpoints

作成: 2026-10-13 / 対象: M8（workflows） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `POST /api/v1/workflows` body `{name,steps}` → `workflow.Save`（name と steps 必須 400）→ 201 `{name}`。
  GET は従来どおり一覧。
- `DELETE /api/v1/workflows/{name}` → `workflow.Remove` → 204。GET は従来どおり定義取得。
- write scope。

## 2. Non-goals

- workflow の実行 EP、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 更新テスト: `cmd.TestWorkflowEndpoints` に save 201・delete 204 を追加。
