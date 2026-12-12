# CreateCode — M5 slice: session changes endpoint

作成: 2026-10-13 / 対象: M5（changes） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `GET /api/v1/sessions/{id}/changes` → `{items:[paths]}`（セッションが変更したファイル。checkpoint の
  Original から path を抽出）。GET=read scope。

## 2. Non-goals

- diff 本文の返却（`/api/v1/diff` を使用）、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestSessionChangesEndpoint`（2 パス）。
