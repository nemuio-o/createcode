# CreateCode — M2b slice: provider effort + ChatStream

作成: 2026-10-13 / 対象: M2b（provider effort / ストリーミング） / ブランチ: `parallel/a`

## 0. 背景

v3.1: `Chat`/`ChatStream` の `opts{Effort}`。`Completer` は不変とし **`ChatStream` は別 interface**。
usage は `include_usage` で取得、budget へ反映。

## 1. 変更（`internal/provider`）

- `ChatRequest` に `reasoning_effort`（omitempty）と `stream_options`（`include_usage`）を追加。
- `ChatOptions{Effort string; IncludeUsage bool}`。`Client.ChatWithOptions` を追加し、`Chat` は
  `ChatWithOptions(..., ChatOptions{})` へ委譲（`Completer` interface は不変）。
- 新規 `stream.go`: `ChatStream(ctx, model, msgs, tools, opts, onDelta)`（SSE を `data:` 行で解析、
  `[DONE]` 終端、`ChatDelta{Content, Usage}` を通知。HTTP 非 2xx はエラー）。

## 2. Non-goals（後続）

- agent 側の `StreamCompleter` interface と effort 配線（budget への usage 反映）。
- model catalog の能力フラグ。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `provider.TestChatWithOptionsSendsEffort`（effort 送信・空は omit）/
  `TestChatStreamParsesSSE`（content 連結・usage・request 形）/`TestChatStreamHTTPError`。
