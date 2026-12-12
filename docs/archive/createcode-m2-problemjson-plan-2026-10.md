# CreateCode — M2 (v3.1) slice: problem+json for all errors

作成: 2026-10-13 / 対象: M2（エラー形式） / ブランチ: `parallel/a`

## 0. 背景

v3.1: エラーは `application/problem+json`（RFC 9457）で type/title/status/detail/instance(+code)。
従来のエラー応答は `{"error": "..."}`（`errMap`）で、形が統一されていなかった。

## 1. 変更（`cmd/createcode/serve.go`）

- `writeJSON` を単一のチョークポイントにし、`status>=400` かつ `errMap`（単一 `"error"` キー）の payload を
  **problem+json へ委譲**。既存の全エラーサイトが自動的に problem+json になる（ハンドラ改修不要）。
- `writeProblem` を RFC 9457 形（`type/title/status/detail/instance`、`instance`=X-Request-Id）へ更新。
  `writeProblemDetail`（title=標準ステータス文言）と `problemBody` を追加。

## 2. Non-goals（後続）

- `code` フィールドの体系化（ドメイン別コード）。
- `AdmitRun` の HTTP 実配線、scopes/429、レート制限。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestProblemJSONError`（400 が problem+json で title/status/detail/instance を持つ）。
  既存の 401 problem+json テスト緑。
