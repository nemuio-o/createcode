# CreateCode — M8 slice: backup verify endpoint

作成: 2026-10-13 / 対象: M8（backup） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `GET /api/v1/backup/verify?path=` → `session.VerifySQLite(path)`（`file:...?mode=ro` で read-only 検証）。
  妥当なら `{ok:true,path}`、不当/不在は 400 problem+json、path 欠落 400。GET=read scope。

## 2. Non-goals

- バックアップからの復元（破壊的。別途設計）、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 更新テスト: `cmd.TestReadyAndBackupEndpoints` に verify 200（正）・400（非DB）を追加。
