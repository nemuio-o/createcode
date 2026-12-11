# CreateCode — M8 slice: support bundle endpoint

作成: 2026-10-13 / 対象: M8（support） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `GET /api/v1/support` → 診断バンドル JSON: `{version, apiVersion, settings(redacted: baseURL/model/profile),
  storage, checks(db/apiKeySet)}`。secret の実値は含めない。GET=read scope。

## 2. Non-goals

- アーカイブ（tar/zip）化、restore、ui-contract.md 更新。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestSupportEndpoint`（200・`apiVersion`/`storage` を含む・secret を含まない）。
