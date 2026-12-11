# CreateCode — M7 slice: recovery + trash endpoints

作成: 2026-10-13 / 対象: M7（復旧・ゴミ箱） / ブランチ: `parallel/a`

## 0. 背景

M7 に recovery/trash/purge がある。既存 `run.PrepareRecovery` と `session.ListTrashedSessions`/
`SetTrashed`/`PurgeTrashed` を API 化。

## 1. 変更（`cmd/createcode/serve.go`）

- `POST /api/v1/recovery` → `run.PrepareRecovery(now)` を実行し結果を返す（ledger 無しは 501）。
- `GET  /api/v1/trash` → `{items: ListTrashedSessions}`。
- `POST /api/v1/trash/purge` → `{purged}`。
- `POST /api/v1/sessions/{id}/trash` → ゴミ箱へ移動、成功 204。
- 変更系は write scope。

## 2. Non-goals（後続の M7/M8）

- logs/notifications/schedules/triggers、trash の restore（現状 store に un-trash API が無い）、
  purge の個別指定。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestTrashAndRecoveryEndpoints`（204 → 一覧 1 件 → purge 1 → recovery 200）。
