# CreateCode — M3 slice 1: `internal/core` EventBus

作成: 2026-10-13 / 対象: M3（イベント基盤 EventBus＋`/events`） / ブランチ: `parallel/a`

## 0. 背景

M3 は EventBus と `/events`（id/replay/resync/多重化）を担う。依存は M2（完了）。依存安全な足場として、
まず **core の EventBus 本体**（serve 非依存・純粋）を実装する。

## 1. 設計（新規 `internal/core/events.go`）

- `Event{ID int64; Type string; Data json.RawMessage; Time int64}`。ID は 1 から単調増加。
- `EventBus`（capacity 指定のリングバッファ＋購読者 fan-out）。
  - `Publish(type, data)` → 次の ID を採番し、保持バッファへ追加（容量超過で最古を破棄）、全購読者へ
    非ブロッキング配信（あふれたら購読者の `Dropped()` を加算）。
  - `LastID()`。
  - `Subscribe(since)` → `since` より新しい保持イベントを replay し、その後ライブ配信。`since` が保持窓より
    古ければ `ErrReplayGap`（呼び出し側はスナップショットで resync）。
- `Subscription{Events() <-chan Event; Dropped() int64; Close()}`。`Close` は冪等で購読解除・チャネル close。

## 2. Non-goals（後続の M3 スライス）

- `serve.go` の `GET /events`（SSE、`Last-Event-ID`/`since`、resync イベント、多重化）配線。
- イベント種別の定義と各ハンドラからの Publish 呼び出し。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- `go test -race ./internal/core/` 緑。
- 新規テスト: `TestEventBusPublishAndReplay` / `TestEventBusLiveDelivery` / `TestEventBusReplayGap` /
  `TestEventBusSlowSubscriberDrops` / `TestEventBusCloseIsIdempotentAndUnsubscribes`。
