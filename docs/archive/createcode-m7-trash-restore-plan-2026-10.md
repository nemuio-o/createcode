# CreateCode — M7 slice: trash restore endpoint

作成: 2026-10-13 / 対象: M7（trash） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `POST /api/v1/trash/{id}/restore` → 既存 `session.Untrash`（`trashed_sessions` から削除）で復元。
  成功 204、未ゴミ箱/不在 404。write scope。

## 2. Non-goals

- 復元の取り消し、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 更新テスト: `cmd.TestTrashAndRecoveryEndpoints` に restore 204・ゴミ箱 0 を追加（purge 前に再ゴミ箱化）。
