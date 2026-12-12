# CreateCode — M3 slice: DB-backed events (persist + gap replay)

作成: 2026-10-13 / 対象: M3（イベント基盤の永続化） / ブランチ: `parallel/a`

## 0. 背景

M3 は `events` 表と id/replay/resync を担う。従来 `/events` はインメモリ EventBus のみで、プロセス外の
再送や再起動後の replay ができなかった。

## 1. 変更

- `internal/session/events.go`: `AppendEvent`（AUTOINCREMENT id を返す）/`EventsSince(since, limit)`/
  `LastEventID`。
- `internal/core/events.go`: `EventBus.PublishAt(id, ...)`（永続 id と同一 id で publish、`next` を更新）。
- `cmd/createcode/serve.go`:
  - `emit` は **DB へ永続化してから** その id で bus に publish（durable とメモリの id を一致）。
  - `handleEvents` の `ErrReplayGap` 時: DB の `EventsSince(since)` を SSE で replay。`since` が永続最古より
    古い場合のみ `resync` を先に送出。DB 未構成/空なら従来どおり `resync`。

## 2. Non-goals（後続）

- `:keepalive`、多重化（session フィルタの購読）、`/ui` cookie 認証。
- M4（承認の永続化・非同期・Auto 廃止）。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `session.TestEventsPersistAndQuery`、`cmd.TestEventsReplayFromDBOnGap`（bus gap で DB から 3 件
  replay）。既存の in-memory replay/resync テスト緑。
