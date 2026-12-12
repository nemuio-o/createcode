# CreateCode — M8 slice: setup detection endpoint

作成: 2026-10-13 / 対象: M8（setup） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `GET /api/v1/setup[?cwd=]` → `{items: setup.Detect(root)}`（環境セットアップ手順の検出、実行はしない）。
  GET=read scope。`internal/setup` に呼び出し元を与える。

## 2. Non-goals

- setup の実行（install コマンド）、github/opinion/devserver 等、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestSetupEndpoint`（go.mod 検出で 1 件以上）。
