# CreateCode — M7 slice: queue drain endpoint

作成: 2026-10-13 / 対象: M7（queue） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `POST /api/v1/queue/run` → `run.Work` で queued job を 1 回消化（各 job をサーバの実行者で実行し
  done/failed/cancelled を確定）→ `{processed}`。ledger 未構成 501、Idempotency-Key 必須。write scope。

## 2. Non-goals

- 常駐ワーカーの起動 EP、schedule trigger、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestQueueRunEndpoint`（1 job 消化・done）。
