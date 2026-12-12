# CreateCode — M7 slice: run cancel + audit endpoints

作成: 2026-10-13 / 対象: M7（実行監視） / ブランチ: `parallel/a`

## 0. 背景

M7 は runs 詳細/cancel/queue/logs/audit/notifications/recovery/trash。まず cancel と audit を載せる
（`run.Store` の `RequestStop`/`AdminSummary`/`ListIntents`、`LiveRegistry.Cancel` は既存）。

## 1. 変更（`cmd/createcode/serve.go`）

- `POST /api/v1/runs/{id}/cancel`: ライブなら `live.Cancel`、そうでなければ台帳に `RequestStop`。
  どちらでも 200（`{cancelled}` / `{stopRequested}`）、どちらにも無ければ 404。`cancel` イベントを emit。
- `GET /api/v1/audit` → `{summary: AdminSummary, intents: 直近50}`。ledger 未構成は 501。

## 2. Non-goals（後続の M7）

- queue/logs/notifications/recovery/trash/purge/schedules/triggers。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestRunCancelEndpoint`（live cancel・durable stop request・404）、
  `cmd.TestAuditEndpoint`（summary/intents）。
