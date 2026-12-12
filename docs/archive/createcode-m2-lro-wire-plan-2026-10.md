# CreateCode — M2 (v3.1) slice: async LRO wired through AdmitRun + adopt

作成: 2026-10-13 / 対象: M2（LRO） / ブランチ: `parallel/a`

## 0. 背景

v3.1: LRO Operation=run。受付は単一 tx の `AdmitRun`（pending）、`202 + Location: /api/v1/runs/{id}`、
executor が pending→running＋lease を担い、agent は渡された runID を採用（二重 run 行なし）。

## 1. 変更

- `internal/core/context.go`: `ContextWithRunID` / `RunIDFromContext`（runID を context で受け渡し）。
- `cmd/createcode/serve.go`:
  - async 分岐を job 経路から **run 経路**へ: 受付前に同時実行スロットを確保（飽和時 **503 + `Retry-After` +
    `Cache-Control: no-cache`**）、`AdmitRun` で pending 作成、`202 + Location: /api/v1/runs/{id}`、
    本文 `{runID, location}`。
  - `runAsync(runID, ...)`: context に runID を載せ、`Adopt` で running 化して `execute`。完了時に
    `SetRunResponse`/`SetRunError` を記録し、未終了なら `Finish`（completed/failed）。スロットは完了で解放。
  - `runPromptCore` は `core.RunIDFromContext(ctx)` を `AgentOptions.AdoptRunID` に渡す（agent は adopt）。
- テスト更新: `TestAsyncPromptReturns202AndRuns`（202/Location/runID、running→completed＋response）。

## 2. Non-goals（後続）

- scopes（read|write|approve|admin）と 403、レート 429、`api_tokens` seed。
- M2b（provider effort + ChatStream）。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
