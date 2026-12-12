# CreateCode — M2 (v3.1) slice: `/api/v1` base + cursor list endpoints

作成: 2026-10-13 / 対象: M2（API 基盤・v3.1） / ブランチ: `parallel/a`

## 0. 背景

v3.1 は base `/api/v1`。旧 EP は利用者ゼロで即削除可。一覧は `{items[], nextCursor}`（不透明 cursor）。

## 1. 変更（`cmd/createcode/serve.go`）

- 全 EP の base を `/api` → **`/api/v1`**（`/api/v1/version` `/sessions` `/session` `/prompt` `/inject`
  `/cancel` `/status` `/events`、`/health` はルート）。
- 一覧 EP を追加:
  - `GET /api/v1/runs` → `run.ListRunsPage`（agent run のみ。kind='job' 除外）。
  - `GET /api/v1/jobs[?status=]` → `run.ListJobsPage`。
  - 応答は `{items, nextCursor}`。`nextCursor` は**不透明**（`base64url(offset)`）。満ページ時のみ設定。
  - `limit`（既定 50・上限 200）と `cursor` クエリ。
- `pageResponse`/`parseLimit`/`encodeCursor`/`decodeCursor` を追加。
- LRO の `Location` を `/api/v1/status?job=<id>` に更新。
- テストを `/api/v1/*` へ更新し、`TestListJobsCursor`（2ページ・重複なし）/`TestListRunsExcludesJobs` を追加。

## 2. Non-goals（後続の v3.1 M2 スライス）

- problem+json の全ハンドラ全面適用（type/instance/code）、ETag/If-Match（428/412）、冪等の SQLite 永続・
  TTL 24h・422/409、`AdmitRun`（pending 単一 tx）と `GET /runs/{id}` の Operation 表現、scopes/監査 actor。
- `serve_test.go` の token 注入（v3.1 は全 EP fail-closed）。
- M2b（provider effort + ChatStream）。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
