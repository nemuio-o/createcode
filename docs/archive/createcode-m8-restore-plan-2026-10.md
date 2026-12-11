# CreateCode — M8 slice: restore endpoint (non-destructive)

作成: 2026-10-13 / 対象: M8（backup+restore） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `POST /api/v1/restore` body `{path,dest,confirm}` → 検証済みバックアップを **別パスへコピー**（ライブ DB は
  上書きしない）。`confirm` 必須（400）、`path`/`dest` 必須、`dest` がライブ DB と同一なら 400、`path` が
  不当なら 400、コピー後に再度 `VerifySQLite`。応答 `{restored:dest}`。Idempotency-Key 必須。write scope。
  復旧は `CREATECODE_DB=<dest>` で再起動して行う（ライブ置換のデータ破壊を避ける）。

## 2. Non-goals

- ライブ DB の直接置換（危険なため）、screenshot/voice/browser。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestRestoreEndpoint`（confirm 無し 400・コピー 200＋検証・ライブ上書き 400）。
