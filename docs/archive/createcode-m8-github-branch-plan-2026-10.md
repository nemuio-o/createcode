# CreateCode — M8 slice: github current-branch endpoint

作成: 2026-10-13 / 対象: M8（github） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `GET /api/v1/github/branch[?cwd=]` → `github.CurrentBranch`（git）→ `{branch}`。失敗 502。
  ランナーは `server.gh`（既定 `github.Exec`＝git 実行）。GET=read scope。

## 2. Non-goals

- ブランチ切替、screenshot/voice、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestGitHubBranchEndpoint`（git スタブで branch=main）。
