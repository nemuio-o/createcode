# CreateCode — M6 slice: project delete endpoint

作成: 2026-10-13 / 対象: M6（projects） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `DELETE /api/v1/projects?path=` → `DeleteProject`。path 必須（400）、不在 404、成功 204。
  write scope。

## 2. Non-goals

- project の一括削除、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 更新テスト: `cmd.TestProjectWriteEndpoints` に 204 と一覧 0 を追加。
