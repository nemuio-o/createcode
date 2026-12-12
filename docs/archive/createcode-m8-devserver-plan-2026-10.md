# CreateCode — M8 slice: devserver detection endpoint

作成: 2026-10-13 / 対象: M8（devserver） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `GET /api/v1/devserver[?cwd=]` → `{detected, server}`（`devserver.Detect`：Node/Django の起動構成を
  **検出のみ**。起動はしない）。GET=read scope。

## 2. Non-goals

- dev server の起動/停止、preview/screenshot、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestDevServerEndpoint`（package.json の dev script を検出）。
