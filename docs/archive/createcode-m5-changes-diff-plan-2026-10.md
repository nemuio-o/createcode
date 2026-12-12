# CreateCode — M5 slice: read-only workspace endpoints (changes/diff)

作成: 2026-10-13 / 対象: M5（ワークスペース） / ブランチ: `parallel/a`

## 0. 背景

M5 はワークスペース（fs/git/changes/diff/comments/verify/checkpoints）を API 化する。まず読み取り専用の
変更一覧と差分を serve に載せる（既存 CLI `changes`/`diff` と同等ロジック）。

## 1. 変更（`cmd/createcode/serve.go`）

- `GET /api/v1/changes[?cwd=]` → `git status --porcelain` を `{items:[{status,path}]}` に解析。
  非 git は 400 problem+json。
- `GET /api/v1/diff[?cwd=]` → `git --no-pager diff` の `{diff}`。
- `workspaceRoot(r)`（`cwd` クエリ or サーバの cwd）と `parsePorcelain`（rename `a -> b` を考慮）。
- いずれも GET=read scope。

## 2. Non-goals（後続の M5）

- fs/replace/move/copy、comments、verify、checkpoints、git stage/commit、412(If-Match) 連携。
- 端末 SSE、`/ui`。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestParsePorcelain`、`cmd.TestChangesAndDiffEndpoints`（git 未導入時は skip）。
