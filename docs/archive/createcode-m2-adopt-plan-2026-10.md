# CreateCode — M2 (v3.1) slice: Adopt (pending→running) + pending TTL recovery

作成: 2026-10-13 / 対象: M2（LRO 実行開始の土台） / ブランチ: `parallel/a`

## 0. 背景

v3.1: 受付は `AdmitRun` で run.status=pending。実行開始時に pending→running と lease 取得を行い、
二重 run 行を作らない。pending は作成時刻 TTL で回収（即時回収は禁止）。

## 1. 変更（`internal/run/run.go`）

- `Adopt(ctx, runID) (leaseID, error)`: pending（または running）の run を running へ遷移し、既存 lease を
  置換して新規 lease を取得（running への再 Adopt は更新として冪等）。missing/terminal はエラー。
- `pendingTTLms = 10 分`。`Reconcile` に **pending TTL 回収**を追加:
  `status='pending' AND kind!='job' AND time_created < now-pendingTTL` を `interrupted_unknown` 化。

## 2. Non-goals（後続）

- `agent.Run` の `runID` 採用（`Ledger.Adopt/Start` を interface に追加し、HTTP 経路が渡した runID を使う）。
  現状 `AdmitRun` は serve 未配線（async は job 経路のまま）。
- admission の 503(no-cache)+Retry-After、scopes/429。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `run.TestAdoptPendingRun`（running 化＋lease 1 本、再 Adopt で更新、missing エラー）、
  `run.TestReconcileRecoversStalePending`（TTL 前は不介入、経過後に回収）。
