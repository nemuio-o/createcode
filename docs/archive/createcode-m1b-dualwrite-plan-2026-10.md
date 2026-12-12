# CreateCode — M1b (v3.1) core: job→run backfill + dual-write

作成: 2026-10-13 / 対象: M1b（DB 前置の本体） / ブランチ: `parallel/a`

## 0. 背景

前スライスで migration manager・列追加・`kind` フィルタを入れた。本スライスは M1b の本体:
`job` を残したまま `run` を作業キューでも使えるようにする（非破壊・前方のみ）。

## 1. 変更（`internal/run/run.go`）

- `StatusPending="pending"`、`KindJob="job"`、`jobToRunStatus`（queued→pending / running→running /
  done→completed / failed→failed / cancelled→cancelled）。
- **backfill（版53）**: `INSERT OR IGNORE INTO run(...kind='job'...) SELECT ... FROM job`。version ガード＋
  `INSERT OR IGNORE` で冪等。`job` は残す。
- **dual-write（各 1 tx、job と run 影を同時更新）**:
  - `EnqueueJob`: job(queued) ＋ run(kind='job', status=pending, prompt/mode/cwd, id=jobID)。
  - `claimJob`: job(running) ＋ run(status=running)。
  - `FinishJob`: job(terminal) ＋ run(status=写像, error, time_ended)。
  - `FailStaleRunningJobs`: job(running→failed) ＋ run(kind='job' running→failed)。
- job 由来 run は `process_lease` を付けず、`Reconcile` は `kind!='job'` で対象外（前スライス）。
- run 影は `ListRuns*`/`ListRunsPage`/`AdminSummary`/`ListUnknown` から除外（前スライス）。

## 2. 次スライス（M1c・今回未実施）

- readers/claim の run 化完了後、`createcode migrate --apply`（`Manual` step、backup 必須・`VerifySQLite`
  成功時のみ）で `job` を DROP。**自動 DROP はしない**。
- WAL 判断（`VACUUM INTO` backup 整合確認後）。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `TestJobDualWrite` / `TestFailStaleRunningJobsDualWrites` / `TestJobToRunBackfill`
  （＋前スライスの kind フィルタ・migration 記録テスト）。
