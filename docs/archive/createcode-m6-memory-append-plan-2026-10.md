# CreateCode — M6 slice: memory append endpoint

作成: 2026-10-13 / 対象: M6（memory） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `POST /api/v1/memory` body `{text}` → `.createcode/memory.md` に追記（ディレクトリ作成込み）。成功 204、
  text 欠落 400。GET は従来どおり本文取得。write scope。

## 2. Non-goals

- memory の編集/削除、rules/plugins の更新、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 更新テスト: `cmd.TestMemoryAndPluginsEndpoints` に append 204 と追記確認を追加。
