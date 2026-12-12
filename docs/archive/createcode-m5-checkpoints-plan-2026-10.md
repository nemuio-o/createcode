# CreateCode — M5 slice: checkpoint + revert endpoints

作成: 2026-10-13 / 対象: M5（checkpoints） / ブランチ: `parallel/a`

## 0. 背景

M5 に checkpoints/revert EP がある。既存 `internal/checkpoint`（before-write スナップショット）を API 化。

## 1. 変更（`cmd/createcode/serve.go`）

- `GET  /api/v1/sessions/{id}/checkpoints` → `{items:[{path,existed}]}`（本文は含めない）。
- `POST /api/v1/sessions/{id}/revert` → body `{cwd}`（省略時はサーバ cwd）。`checkpoint.Revert` を実行し
  `{restored,deleted}` を返す。write scope。

## 2. Non-goals（後続の M5）

- fs read/write と If-Match(412)、git stage/commit、verify EP。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestCheckpointAndRevertEndpoints`（一覧 1 件・revert で復元）。
