# CreateCode — M8 slice: github PR diff + review comments endpoints

作成: 2026-10-13 / 対象: M8（github） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `GET /api/v1/github/pr/diff?number=&repo=` → `github.PRDiff` → `{diff}`。
- `GET /api/v1/github/pr/comments?number=&repo=` → `github.ReviewComments` → `{items}`。
- `number` 不正 400、gh 失敗 502。ランナーは `server.gh`（テストでスタブ差し替え）。

## 2. Non-goals

- レビュー投稿・マージ、screenshot/voice、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 更新テスト: `cmd.TestGitHubIssuesAndPRsEndpoints` に pr diff・pr comments を追加。
