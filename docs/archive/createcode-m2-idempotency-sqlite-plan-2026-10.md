# CreateCode — M2 (v3.1) slice: SQLite-backed idempotency (TTL/422/409)

作成: 2026-10-13 / 対象: M2（冪等） / ブランチ: `parallel/a`

## 0. 背景

v3.1 の冪等: `Idempotency-Key`、scope=EP×token subject×key、TTL 24h、**SQLite 永続**、完了応答を再送、
同一キー異ボディ=422、実行中(concurrent)=409、変更系 POST のみ。

## 1. 変更

- `internal/run/idem.go`: `IdemClaim`（pending を `INSERT OR IGNORE`、claimed 判定）/`IdemGet`（期限切れは
  削除して不在扱い）/`IdemComplete`（status=HTTP コード, response 保存）/`IdemDelete`。`IdemTTL=24h`。
- `cmd/createcode/serve.go`: 冪等ミドルウェアを **ledger の idempotency テーブル**へ切替（インメモリ廃止）。
  - `scope = METHOD + " " + path + "|" + token`、`reqHash = sha256(body)`。
  - 既存行: `pending`→409、`reqHash` 不一致→422、一致→保存応答を `Idempotent-Replay: true` で再送。
  - 未クレーム時は実行し、<500 は完了記録、5xx は削除（再試行可）。

## 2. Non-goals（後続）

- ETag/If-Match（428/412）、problem+json の全ハンドラ全面適用、`AdmitRun` の HTTP 実配線、scopes/429。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `run.TestIdempotencyLifecycle`（claim/再claim/complete/TTL 失効）/`run.TestIdemDelete`、
  `cmd.TestIdempotencyMismatch422` / `cmd.TestIdempotencyInFlight409`（既存 replay テストも緑）。
