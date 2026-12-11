# CreateCode — M8 slice: worktree create/remove endpoints

作成: 2026-10-13 / 対象: M8（worktrees） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `POST /api/v1/worktrees` body `{cwd,name}` → `worktree.Create`（name 必須 400）→ 201 `{name,path}`。
  GET は従来どおり一覧。
- `DELETE /api/v1/worktrees/{name}?cwd=&force=1` → `worktree.Remove` → 204。
- write scope。

## 2. Non-goals

- worktree の割当（Assign/detached）EP、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestWorktreeCreateRemoveEndpoints`（201・204。git 未導入時は skip）。
