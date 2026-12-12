# CreateCode — M8 slice: ready + backup endpoints

作成: 2026-10-13 / 対象: M8（lifecycle） / ブランチ: `parallel/a`

## 0. 背景

M8 に backup（+restore）と health/ready がある。`session.Store.Backup`（VACUUM INTO）を API 化。

## 1. 変更（`cmd/createcode/serve.go`）

- `GET /api/v1/ready` → DB ping 成功で `{ready:true,db:"ok"}`、失敗は 503。
- `POST /api/v1/backup` body `{path?}`（省略時は既定 DB の `.bak`）→ `session.Backup` を実行し
  `{backup: path}`。POST=write scope。

## 2. Non-goals（後続の M8/M9）

- import/restore、doctor/support-bundle/search、M9 硬化（CORS/Origin・`/ui`）。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestReadyAndBackupEndpoints`（ready 200・backup ファイル生成・`VerifySQLite` 合格）。
