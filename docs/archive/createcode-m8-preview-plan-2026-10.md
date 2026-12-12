# CreateCode — M8 slice: preview URL endpoint

作成: 2026-10-13 / 対象: M8（preview） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `GET /api/v1/preview[?cwd=]` → `{detected, url, server}`。dev server を検出し `Server.PreviewURL()` を返す
  （起動はしない）。GET=read scope。

## 2. Non-goals

- preview の実起動・ブラウザ起動・screenshot、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestPreviewEndpoint`（port 4321 を URL に含む）。
