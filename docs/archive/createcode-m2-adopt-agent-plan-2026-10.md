# CreateCode — M2 (v3.1) slice: agent adopts an admitted runID

作成: 2026-10-13 / 対象: M2（LRO 実行開始） / ブランチ: `parallel/a`

## 0. 背景

v3.1: HTTP/serve 経路は `AdmitRun` が採番した runID を agent に渡し、executor が pending→running＋lease を
担う。`agent.Run` は **runID が空のときだけ**自身で `Begin` する（CLI 直呼び互換）。二重 run 行を作らない。

## 1. 変更

- `internal/agent`:
  - `Ledger` interface に `Adopt(ctx, runID) (leaseID, error)` を追加。
  - `Agent.adoptRunID` と `SetAdoptRunID`。`Run` は adoptRunID があれば `Adopt`、そうでなければ従来どおり
    `Begin`。
- `internal/run`: `LiveStore.Adopt`（`Store.Adopt` を呼び、live registry と OnBegin を通知）。
- `internal/core`: `AgentOptions.AdoptRunID` → `SetAdoptRunID`。
- `internal/agent/agent_test.go`: `fakeLedger.Adopt` と `TestRunAdoptsProvidedRunID`
  （Adopt が使われ Begin は呼ばれない）。

## 2. Non-goals（後続）

- serve の async を `AdmitRun`+`Adopt` 経路へ切替え（現行 async は job 経路）。admission 503/Retry-After。
- scopes/429。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
