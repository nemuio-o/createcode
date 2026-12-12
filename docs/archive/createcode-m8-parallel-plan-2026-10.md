# CreateCode — M8 slice: parallel DAG endpoint

作成: 2026-10-13 / 対象: M8（parallel） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `POST /api/v1/parallel` body `{cwd?,max,tasks:[{id,deps,prompt,mode}]}` → `parallel.Run` で DAG を同時実行。
  各タスクはサーバ実行者（`s.execute`）で実行し `{results}` を返す。tasks 必須 400、DAG 不正（循環等）400。
  Idempotency-Key 必須。write scope。

## 2. Non-goals

- worktree 分離・自動マージ、レート制限連携、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestParallelEndpoint`（2 タスク・依存・runFn 2 回）。
