# CreateCode — M2 slice: sessions list cursor pagination

作成: 2026-10-13 / 対象: M2（一覧の不透明カーソル） / ブランチ: `parallel/a`

## 1. 変更

- `internal/session/store.go`: `ListSessionsPage(ctx, limit, offset)`（非アーカイブ・非ゴミ箱、安定順
  `pinned DESC, updated_at DESC, id DESC`）。
- `cmd/createcode/serve.go`: `GET /api/v1/sessions` を `{items, nextCursor}` へ（`limit`・不透明 `cursor`）。
  作成（POST）は不変。

## 2. Non-goals

- 破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 更新テスト: `cmd.TestSessionCreateEndpoint` を `{items}` へ。
