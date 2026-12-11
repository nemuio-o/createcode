# CreateCode — M6 slice: profiles listing endpoint

作成: 2026-10-13 / 対象: M6（profiles） / ブランチ: `parallel/a`

## 1. 変更

- `internal/config`: `ProfileNames(dir)`（`profile.<name>.<key>` から name を収集、ソート済み）を追加。
- `cmd/createcode/serve.go`: `GET /api/v1/profiles[?cwd=]` → `{items: config.ProfileNames(root)}`。
  GET=read scope。

## 2. Non-goals

- profile の作成/削除、profile 切替、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestProfilesEndpoint`（home/work をソート順で返す）。
