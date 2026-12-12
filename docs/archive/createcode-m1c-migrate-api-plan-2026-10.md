# CreateCode — M1c/M8 slice: migrations status + manual apply endpoints

作成: 2026-10-13 / 対象: M1c/M8（migrate） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `GET /api/v1/migrations` → `{applied:[versions]}`（`schema_migrations`）。
- `POST /api/v1/migrate/apply` body `{confirm:true}`:
  未確認は 400。`VACUUM INTO <db>.pre-apply.bak` → `session.VerifySQLite`（mode=ro）→ 成功時のみ
  `session.ApplyManualMigrations`＋`run.ApplyManualMigrations` を適用。**検証失敗なら適用しない**。
  応答 `{applied:true, backup}`。POST=write scope。

CLI `createcode migrate --apply` と同じ安全弁（backup＋検証）を API からも提供する。

## 2. Non-goals

- バックアップからの復元（live DB 置換。破壊的なので別途設計）。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestMigrationEndpoints`（applied 非空・confirm 無し 400・confirm あり backup 生成＋検証）。
