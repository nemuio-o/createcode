# CreateCode — M1b (v3.1) DB front-load: migration manager + schema additions

作成: 2026-10-13 / 対象: M1b / ブランチ: `parallel/a`

## 0. 背景

v3.1 は M2 より前に M1b（DB 前置）→ M1c（`job` DROP）を要求する。既存 `session`/`run` の migrate は
`ALTER` を黙殺しており、変更履歴の管理が無い。

## 1. 本スライス（加算的・前方のみ・既存挙動維持）

- **新規 `internal/migrate`**: `schema_migrations` 管理。既存 DB はテーブル有無で baseline(0) を seed。
  各 step は版順にトランザクションで適用し記録、**エラーは黙殺しない**。`Manual` step は
  `allowManual` 無しでは実行しない（M1c の DROP 用）。`AddColumn`（PRAGMA 確認して不足時のみ）/`TableExists`
  /`ColumnExists`/`CreateTable` ヘルパ。
- **`internal/session`**: `migrate` を manager 経由に。`ALTER` 黙殺を撤廃（guard 付き step）。
  - 版2: 追加テーブル `events` / `approvals` / `api_tokens` / `idempotency` / `notifications` / `errors`。
  - 版3: `UNIQUE(session_id,seq)` インデックス（既存重複時は `ROW_NUMBER()` で採番し直してから作成）。
  - `AppendMessages` を `MAX(seq)+1` 採番へ（tx 内、`UNIQUE` と整合）。
- **`internal/run`**: `migrate` を manager 経由に。guard 付き step で run 列 `prompt/mode/cwd/error/kind/
  response`（ほか既存列）と `tool_intent.actor` を追加。`Begin` は `kind='agent'`。`Run.Kind` と
  `runColumns`/`scanRun` に反映。
  - **run 読取の `kind!='job'` フィルタ必須化**: `ListRuns`/`ListRunsBySession`/`ListChildRuns`/
    `ListRunsPage`/`Reconcile`/`ListUnknown`/`AdminSummary`。
- **`VerifySQLite`** を `file:...?mode=ro` で read-only 化（WAL 判断より前に実施）。

## 2. 次スライス（未実施・このコミットに含めない）

- **job→run の非破壊移行**: 既存 `job` の backfill（version ガード＋`INSERT OR IGNORE`）と、
  `EnqueueJob`/`claimJob`/`FinishJob`/`FailStaleRunningJobs` の **dual-write（1 tx、job は残す）**。
  状態語彙写像: job `queued`→run `pending`、`done`→`completed`。job 由来 run は `process_lease` を付けず
  `Reconcile` の対象外（kind フィルタで担保済み）。
- **M1c**: readers/claim の run 化完了後、`migrate --apply`（backup 必須・検証成功時のみ）で `job` を DROP。
  **自動 DROP はしない**（manager の `Manual` step）。
- WAL 判断（`VACUUM INTO` backup 整合確認後）。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `internal/migrate`（再適用冪等・manual gate・baseline seed・AddColumn）、
  `run.TestMigrationsRecordedAndKindFilter` / `run.TestReconcileIgnoresJobRuns`、
  `session.TestAppendMessagesSeqMonotonic` / `session.TestMessagesUniqueSeqIndexExists`。
