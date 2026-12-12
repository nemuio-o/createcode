# CreateCode — M1c core: run-authoritative work queue

作成: 2026-10-13 / 対象: M1c / ブランチ: `parallel/a`

## 0. 背景

前スライスで `migrate --apply`（backup 検証付き manual DROP）を用意したが、queue の読み書きがまだ
`job` テーブル依存だった。本スライスで queue を `run`（kind='job'）ベースへ切替え、`job` を不要にする。

## 1. 変更（`internal/run`）

- base schema から `job` テーブル／索引の作成を削除（新規 DB は `job` を持たない）。
- 版51（job.cwd）は `migrate.AddColumn` が**テーブル不在なら no-op**（レガシー DB のみ適用）。
- 版53（job→run backfill）は `job` テーブルが**在るときだけ**実行（新規 DB は no-op）。
- queue API を run 化:
  - `EnqueueJob`: `run`(kind='job', status=pending) を INSERT。
  - `ListJobs`/`ListJobsPage`: `run WHERE kind='job'`（status フィルタは job 語彙を run 語彙へ写像）。
  - `claimJob`: `run`(kind='job', pending) を running へ原子的更新（id 指定可）。
  - `FinishJob`: `run`(kind='job') を写像 status・error・time_ended で更新。
  - `FailStaleRunningJobs`: `run`(kind='job', running) を failed へ更新。
  - `runToJobStatus` を追加（pending→queued, completed→done）。
- これにより `job` テーブルを参照するコードが無くなり、`migrate --apply` の DROP が安全。

## 2. 残作業

- WAL 判断（`VACUUM INTO` backup 整合確認後）。
- その後 M2 を再開（v3.1 の `/api/v1`・ETag/If-Match・冪等 TTL 等）。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 既存テスト全緑（`TestJobEnqueueClaimFinish`/`TestJobCWDPreserved`/`TestClaimJobByID`/
  `TestFailStaleRunningJobs`/dual-write/`TestApplyManualMigrationsDropsJob` を run ベースへ更新）。
