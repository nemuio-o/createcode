# CreateCode — M8 slice: github issues/PR list endpoints

作成: 2026-10-13 / 対象: M8（github） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `server.gh github.Runner`（既定 `github.Exec`、テストで差し替え可能）。
- `GET /api/v1/github/issues[?repo=&state=&limit=]`、`GET /api/v1/github/prs[...]` → `{items}`。
  失敗は 502 problem+json。GET=read scope。

## 2. Non-goals

- issue/PR の作成・レビュー（現行 `gh` ランナーは本番ではネットワーク依存）、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestGitHubIssuesAndPRsEndpoints`（スタブ runner で issues/prs 各 1 件）。
