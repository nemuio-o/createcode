# CreateCode — M7 slice: combined logs endpoint

作成: 2026-10-13 / 対象: M7（logs） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `GET /api/v1/logs[?limit=&session=]` → `{runs, intents, jobs}`。`session` 指定で runs/intents を絞る。
  limit 既定 20・上限 200。ledger 未構成は 501。GET=read scope。

## 2. Non-goals

- 期間フィルタ、JSON 出力切替、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestLogsEndpoint`（session 指定で runs 1・intents 1）。
