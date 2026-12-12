# CreateCode — M8 slice: worktrees list endpoint

作成: 2026-10-13 / 対象: M8（worktrees） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `GET /api/v1/worktrees[?cwd=]` → `{items: worktree.List(root)}`。非 git リポジトリは 400 problem+json。
  GET=read scope。

## 2. Non-goals

- worktree の作成/削除 EP（`internal/worktree` に Create/Remove はあるが write 操作）。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestWorktreesEndpoint`（git リポジトリで 200。git 未導入時は skip）。
