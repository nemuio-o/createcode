# CreateCode — M5 slice: git stage/commit endpoints

作成: 2026-10-13 / 対象: M5（git） / ブランチ: `parallel/a`

## 0. 背景

M5 の git 操作（stage/commit）。シェルへ引数を埋め込むとコマンドインジェクションになるため、`exec` で
直接 git を呼ぶ。

## 1. 変更（`cmd/createcode/serve.go`）

- `POST /api/v1/git/stage` body `{cwd, paths[]}` → `git add -- <paths>`。paths は非空かつ `-` 始まり不可（400）。
- `POST /api/v1/git/commit` body `{cwd, message}` → `git commit -m <message>`（message 必須）。
- `runGit(cwd, args...)` は `os/exec`（**シェル経由なし**）で実行し、非ゼロ終了は `isError`。失敗は 400
  problem+json に出力を添える。POST=write scope。

## 2. Non-goals（後続の M5/M6）

- verify EP、terminal SSE、branch/worktree EP。
- M6（agents/projects/settings 等）。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestGitStageCommitEndpoints`（stage 200・`-` パス 400・commit 200・log 反映・
  message 欠落 400。git 未導入時は skip）。
