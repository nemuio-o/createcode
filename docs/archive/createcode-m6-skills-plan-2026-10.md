# CreateCode — M6 slice: skills listing endpoint

作成: 2026-10-13 / 対象: M6（skills） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `GET /api/v1/skills[?cwd=]` → `{items: skill.Discover(<root>/.createcode/skills)}`。
  `internal/skill` に初の呼び出し元を与える。GET=read scope。

## 2. Non-goals

- skills の作成/編集、profiles の EP、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestSkillsEndpoint`（1 件・Name=greeter）。
