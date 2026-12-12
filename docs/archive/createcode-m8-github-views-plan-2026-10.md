# CreateCode — M8 slice: github issue/PR view+create endpoints

作成: 2026-10-13 / 対象: M8（github） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `GET /api/v1/github/issue?number=&repo=` → `github.IssueView`（1 件）。
- `GET /api/v1/github/pr?number=&repo=` → `github.PRView`。
- `POST /api/v1/github/pr` body `{cwd,title,body,base,head,repo,draft}` → `github.CreatePR` → 201 `{url}`。
  title 必須（400）、Idempotency-Key 必須。`number` 不正は 400、gh 失敗は 502。
- ランナーは `server.gh`（既定 `github.Exec`、テストでスタブ差し替え）。

## 2. Non-goals

- PR レビュー・マージ、screenshot/voice、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 更新テスト: `cmd.TestGitHubIssuesAndPRsEndpoints` に issue view 200・pr create 400（キー無し）/201 を追加。
