# CreateCode — M8 slice: github PR review-prompt endpoint

作成: 2026-10-13 / 対象: M8（github） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `GET /api/v1/github/pr/review-prompt?number=&repo=` → `PRView`＋`PRDiff` から `github.ReviewPrompt` を組み立て
  `{prompt}` を返す。number 不正 400、gh 失敗 502。ランナーは `server.gh`。

## 2. Non-goals

- fix-prompt、レビュー投稿・マージ、screenshot/voice、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 更新テスト: `cmd.TestGitHubIssuesAndPRsEndpoints` に review-prompt を追加。
