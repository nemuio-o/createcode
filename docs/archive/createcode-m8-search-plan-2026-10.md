# CreateCode — M8 slice: search endpoint

作成: 2026-10-13 / 対象: M8（search） / ブランチ: `parallel/a`

## 0. 背景

M8 に search がある。既存 `session.Search` を API 化。

## 1. 変更（`cmd/createcode/serve.go`）

- `GET /api/v1/search?q=&limit=` → `{items: []session.Hit}`。`q` 必須（400）。limit 既定 20・上限 100。
  GET=read scope。

## 2. Non-goals

- `SearchFiltered` のフィルタ（role/session/期間）、import/restore、M9 の `/ui` 等。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestSearchEndpoint`（ヒット 1 件・`q` 欠落 400）。
