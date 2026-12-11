# CreateCode — M3 slice 2: `/api/events` SSE wiring

作成: 2026-10-13 / 対象: M3（イベント基盤） / ブランチ: `parallel/a`

## 0. 背景

M3 slice 1 で `core.EventBus`（replay バッファ＋fan-out）を実装した。本スライスで serve に
`GET /api/events`（SSE）を配線し、イベントを発行する。

## 1. 変更（`cmd/createcode/serve.go`）

- `server.bus *core.EventBus`（`newServer` で容量 256）と `emit(type, v)`（JSON 化して publish）。
- `GET /api/events`（`handleEvents`）:
  - SSE ヘッダ（`text/event-stream`）を先に送出し flush。
  - `since` を `Last-Event-ID` ヘッダ → `?since=` の順で解決。
  - `bus.Subscribe(since)`。`ErrReplayGap` なら `resync` イベントを送出し、現在の `LastID` から再購読。
  - イベントを `id/event/data` で書き、毎回 flush。クライアント切断（`r.Context()`）で終了。
- イベント発行: `/api/prompt` 成功時 `prompt`（done）、async 受付時 `prompt`（accepted）、`/api/cancel`
  成功時 `cancel`。

## 2. Non-goals（後続）

- イベント種別の網羅（queue/run の状態遷移すべて）。
- 多重化（複数セッションの購読フィルタ）。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `TestEventsReplay`（since=0 で replay）/ `TestEventsResyncOnGap`（窓外で resync イベント）。
