# CreateCode — M7 slice: session create endpoint

作成: 2026-10-13 / 対象: M7（sessions） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `POST /api/v1/sessions` body `{title,cwd,model}` → `CreateSession` → 201 `{id}`。GET は従来どおり一覧。
  不正 JSON 400、作成失敗 400。write scope。

## 2. Non-goals

- セッションの複製、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestSessionCreateEndpoint`（201・一覧に反映）。
