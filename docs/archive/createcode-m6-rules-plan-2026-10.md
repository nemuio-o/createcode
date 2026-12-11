# CreateCode — M6 slice: rules listing endpoint

作成: 2026-10-13 / 対象: M6（rules） / ブランチ: `parallel/a`

## 1. 変更

- `internal/config/rules.go`: `FileRules.All()`（読込順のコピー）を追加。
- `cmd/createcode/serve.go`: `GET /api/v1/rules[?cwd=]` → `{items: config.LoadFileRules(root).All()}`。
  `.createcode/rules/*.md` を列挙。GET=read scope。

## 2. Non-goals

- rules の編集、hooks/mcp/skills/profiles の EP、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestRulesEndpoint`（1 件・body 非空）。
