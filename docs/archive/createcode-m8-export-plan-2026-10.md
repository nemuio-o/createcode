# CreateCode — M8 slice: session export endpoint (sanitize)

作成: 2026-10-13 / 対象: M8（export） / ブランチ: `parallel/a`

## 0. 背景

M8 は export/import 等。既存 `session.Export` と `session.SanitizeExport`（ID107）を API 化。

## 1. 変更（`cmd/createcode/serve.go`）

- `GET /api/v1/sessions/{id}/export[?sanitize=1]` → セッション export。`sanitize=1` で秘匿を伏せる。
  不在 404。GET=read scope。

## 2. Non-goals（後続の M8/M9）

- import/backup/restore/doctor/support-bundle/search、M9 硬化（CORS/Origin・`/ui`・`VerifySQLite` ro 仕上げ）。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestSessionExportEndpoint`（秘匿がそのまま／sanitize で `[REDACTED]`／不在 404）。
