# CreateCode — M7 slice: reconcile endpoint

作成: 2026-10-13 / 対象: M7（recovery） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `POST /api/v1/reconcile` → `ledger.Reconcile(now)` を実行し `{runs,intents}` を返す（ledger 未構成 501）。
  write scope。

## 2. Non-goals

- 自動再実行、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestReconcileEndpoint`（失効 lease の run を 1 件回収）。
