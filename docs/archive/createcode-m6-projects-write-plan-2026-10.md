# CreateCode — M6 slice: projects write endpoints

作成: 2026-10-13 / 対象: M6（projects） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `POST /api/v1/projects` body `{path,name}` → `UpsertProject`（path 必須 400）→ 201。
- `POST /api/v1/projects/favorite` body `{path,favorite}` → `SetProjectFavorite` → 204。
- GET は従来どおり一覧。write scope。

## 2. Non-goals

- project の削除 EP、workspace 切替、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestProjectWriteEndpoints`（201・path 欠落 400・favorite 204 と反映）。
