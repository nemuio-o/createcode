# CreateCode — M8 slice: session import endpoint

作成: 2026-10-13 / 対象: M8（import） / ブランチ: `parallel/a`

## 0. 背景

M8 に import がある。既存 `session.Import` を API 化。

## 1. 変更（`cmd/createcode/serve.go`）

- `POST /api/v1/sessions/import` body = Export JSON → `session.Import` で新セッションを作成し 201 `{id}`。
  不正 JSON は 400。write scope。（literal パスは `{id}` より優先される。）

## 2. Non-goals

- restore（バックアップからの復元。破壊的なので別スライス）、doctor/support-bundle。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestSessionImportEndpoint`（201・新 id・メッセージ移行・不正 400）。
