# CreateCode — M8 slice: github Actions runs endpoint

作成: 2026-10-13 / 対象: M8（github） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `GET /api/v1/github/runs[?repo=&branch=&limit=]` → `github.Runs`（gh run list）→ `{items}`。失敗 502。
  ランナーは `server.gh`。GET=read scope。

## 2. Non-goals

- run の再実行・ログ取得、screenshot/voice、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 更新テスト: `cmd.TestGitHubIssuesAndPRsEndpoints` に runs 1 件を追加。
