# CreateCode — M7 slice: schedule trigger endpoint

作成: 2026-10-13 / 対象: M7（triggers） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `POST /api/v1/schedules/{id}/trigger` → 該当 schedule のプロンプトをキューへ enqueue（今すぐ実行）し
  `{jobID}` を返す。不在 404、ledger 未構成 501、Idempotency-Key 必須。write scope。`schedule` イベント emit。

## 2. Non-goals

- cron 式の解釈・次回時刻計算、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 更新テスト: `cmd.TestSchedulesEndpoints` に trigger 201＋queued job 1 を追加。
