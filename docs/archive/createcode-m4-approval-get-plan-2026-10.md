# CreateCode — M4 slice: approval lookup endpoint

作成: 2026-10-13 / 対象: M4（approvals） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `GET /api/v1/approvals/{id}` → 1 件の承認を返す。不在 404。GET=read scope。

## 2. Non-goals

- 承認の削除、承認の一括、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 更新テスト: `cmd.TestApprovalEndpoints` に GET 200 を追加。
