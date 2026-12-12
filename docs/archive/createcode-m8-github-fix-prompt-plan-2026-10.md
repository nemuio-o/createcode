# CreateCode — M8 slice: github PR fix-prompt endpoint

作成: 2026-10-13 / 対象: M8（github） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `GET /api/v1/github/pr/fix-prompt?number=&repo=` → `PRView`＋`ReviewComments` から `github.FixPrompt` を組み立て
  `{prompt}` を返す。number 不正 400、gh 失敗 502。ランナーは `server.gh`。

## 2. Non-goals

- レビュー投稿・マージ、screenshot/voice、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 更新テスト: `cmd.TestGitHubIssuesAndPRsEndpoints` に fix-prompt を追加。
