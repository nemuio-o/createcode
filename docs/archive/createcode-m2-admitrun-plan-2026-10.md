# CreateCode — M2 (v3.1) slice: AdmitRun + GET /api/v1/runs/{id}

作成: 2026-10-13 / 対象: M2（LRO Operation=run） / ブランチ: `parallel/a`

## 0. 背景

v3.1 の LRO は Operation=run。受付は run.status=pending と idempotency 行を**単一 tx**で作る `AdmitRun`。
`GET /runs/{id}` は `{name, done, metadata, response?|error?}` を返す。

## 1. 変更

- `internal/run`:
  - `StatusInterrupted` を追加。
  - `AdmitRun(ctx, sessionID, prompt, mode, cwd, idemScope, idemKey, reqHash) (runID, error)`:
    単一 tx で run(pending, kind='agent', prompt/mode/cwd) と（key 指定時）idempotency 行
    （expires_at=+24h, status=pending）を INSERT。tx 内で共有 `*sql.DB` を使うヘルパは呼ばない。
  - `SetRunResponse` / `SetRunError`。
  - `Run` に `Prompt/Mode/CWD/Error/Response` を追加し `runColumns`/`scanRun` を更新。
  - 版54: `idempotency` テーブルを（session 未初期化でも）作成。
- `cmd/createcode/serve.go`: `GET /api/v1/runs/{id}`（`handleRun`）を追加。status 写像:
  completed→`response`、failed/cancelled/interrupted_unknown→`error`、pending/running→`done=false`。
  未存在は 404 problem+json。

## 2. Non-goals（後続）

- `agent.Run` の `runID` 採用（`Ledger.Adopt/Start`、pending→running と lease 取得）と、HTTP 経路の
  `AdmitRun` 実配線（現行 async は job 経路のまま）。
- ETag/If-Match、problem+json 全面適用、冪等の 422/409、token fail-closed、scopes。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `run.TestAdmitRun`（pending 行＋冪等行）、
  `cmd.TestGetRunOperation`（pending/completed/failed の response/error）、`TestGetRunNotFound`。
