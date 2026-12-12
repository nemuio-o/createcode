# integration9: unit/plangate を master へ

- 作業ブランチ: `integration/nonui9`
- 基点: `origin/master` = `ae6d35e`
- マージ対象: `unit/plangate` (`a6bdf93`) のみ
- 対象外: `unit/planmd` (`9d073f6`) は既に master に含まれる
- push 先: `master`
- push hash: `63c8673` (`Merge branch 'unit/plangate' into integration/nonui9`)

## 競合と解消

- `cmd/createcode/serve.go`: `sessions/{id}/model` と `sessions/{id}/plan` /
  `sessions/{id}/plan/decision` のルート登録を両方残した。
- `internal/apiroutes/routes.go`: 上記 3 ルートの定義を両方残した。
- `internal/session/store.go`: master の migration 9 (message search FTS) と
  10 (unknown token usage) を維持し、plangate の session plans を
  Version 11 に振り直した。版番号の重複は解消。
- `docs/openapi.json`: `go run ./cmd/openapi-gen` で再生成 (166 paths / 207 operations)。
  model と plan の両ルートが含まれることを確認。
- `cmd/createcode/main.go` / `cmd/openapi-gen/main.go` / `internal/core/registry.go` /
  `internal/agent/mode.go` / `internal/tool/defaults.go` などは自動マージ。両機能を維持。

## マージ後の確認

- `go build ./...`: exit 0
- 競合解消ファイル (serve.go / routes.go / store.go) は改行を LF に正規化し、
  `gofmt -l` は空 (exit 0)
- `go vet ./...`: exit 0
- マージコミット: `63c8673`

## 最終ゲート

| ゲート | 結果 |
| --- | --- |
| `go vet ./...` | exit 0 |
| `go test ./internal/... -count=1 -timeout=1800s` | ok (全パッケージ) |
| `go test ./cmd/createcode -count=1 -timeout=1800s` | ok (274.239s) |
| `go run ./cmd/ci` | passed (go 1094.67s / desktop 55.34s / frontend 68.42s / safety 53.83s) |
| `git diff --stat origin/master -- desktop docs/createcode-ui-acceptance-2026-10.md` | 空 |
| `git diff --check` | 空 |

## 未解決

- なし
