# CreateCode — M1c slice: `migrate --apply` (manual, backup-gated DROP)

作成: 2026-10-13 / 対象: M1c / ブランチ: `parallel/a`

## 0. 背景

M1c は `job` を廃止する。破壊的 DROP は自動実行禁止・backup 必須・検証成功時のみ、という方針。

## 1. 変更

- `internal/run`: Manual step `version 99 "drop job"`（`DROP TABLE IF EXISTS job`）。`New()` の auto 適用
  (`allowManual=false`) では走らない。`run.ApplyManualMigrations(ctx, db)` を追加。
- `internal/session`: `session.ApplyManualMigrations(ctx, db)` を追加（現時点で manual step は無いが対称性）。
- `cmd/createcode/main.go`: `createcode migrate [--apply]` を追加。
  - 既定: スキーマは auto 適用済みである旨と manual step には `--apply` が必要な旨を表示（変更なし）。
  - `--apply`: `session.Backup` で `<db>.bak` を取得 → `session.VerifySQLite`（`mode=ro`）で検証 →
    成功時のみ session/run の manual migration を適用。検証失敗時は適用しない。
- help に `migrate` を追記。

## 2. 重要な運用順序（残作業）

- 現時点では work-queue の読み書きは依然 `job` テーブル（dual-write で `run` 影を維持）。
  **`migrate --apply` を実運用で実行するのは、readers/claim の run 化を完了してから**にする
  （それ以前に実行すると `job` 依存コードが壊れる）。本スライスはコマンドと安全弁（backup/verify/
  Manual gate）を用意するところまで。
- 次スライス: `ListJobs`/`claimJob`/`FinishJob`/`FailStaleRunningJobs` を `run`（kind='job'）ベースへ
  切替 → その後 `migrate --apply`。WAL 判断もその後。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `run.TestApplyManualMigrationsDropsJob`（auto では job 残存、manual 適用で DROP、run 影は残存）。
