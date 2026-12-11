# CreateCode — M7 slice: run intents endpoint

作成: 2026-10-13 / 対象: M7（logs） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `GET /api/v1/runs/{id}/intents[?limit=]` → `{items: ledger.ListIntentsByRun}`。ledger 未構成 501。
  GET=read scope。

## 2. Non-goals

- intent の削除、期間フィルタ、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestRunIntentsEndpoint`（2 件）。
