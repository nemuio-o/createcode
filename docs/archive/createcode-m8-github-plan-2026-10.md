# CreateCode — M8 slice: github context endpoint (offline)

作成: 2026-10-13 / 対象: M8（github） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `GET /api/v1/github[?cwd=]` → `{repo:"owner/repo", remote, branch}`。ローカル git 設定のみ参照
  （`git remote get-url origin`＋`git rev-parse --abbrev-ref HEAD`）。GitHub API へは接続しない。
  origin 不在は 400。GET=read scope。`parseRepo` は https/ssh リモートを解析。

## 2. Non-goals

- `gh` 経由の issue/PR 操作（ネットワーク）、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestParseRepo` / `cmd.TestGitHubEndpoint`（remote add した repo。git 未導入時は skip）。
