# CreateCode — M8 slice: isolate endpoint

作成: 2026-10-13 / 対象: M8（isolate） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `POST /api/v1/isolate` body `{cwd?,name,command,keep}` → workspace リポジトリに detached worktree を作成し、
  `tool.RunShellWithEnv`（SanitizedEnv）で command を実行。既定で worktree を掃除。応答
  `{isError,output,worktree,cleaned}`。非 git 400、command 必須 400、Idempotency-Key 必須。write scope。

## 2. Non-goals

- worktree の自動マージ、screenshot/voice/browser、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestIsolateEndpoint`（git repo で echo → output・cleaned。git 未導入時は skip）。
