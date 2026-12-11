# CreateCode — M2b slice: agent effort wiring (optionable completer)

作成: 2026-10-13 / 対象: M2b（effort 配線） / ブランチ: `parallel/a`

## 0. 背景

v3.1: `Chat` に `opts{Effort}`。`Completer` は不変。provider 側で `ChatWithOptions` を用意済み（前スライス）。

## 1. 変更

- `internal/agent`: 追加 interface `OptionCompleter`（`ChatWithOptions(ctx, model, msgs, tools, opts)`）。
  `Agent.chat` ヘルパを新設し、client が `OptionCompleter` を実装していれば `provider.ChatOptions{Effort}`
  を渡し、そうでなければ従来の `Completer.Chat`。ループ/compaction の 2 呼び出しを置換。
  `Agent.SetEffort` / `effort` フィールド。
- `internal/core`: `AgentOptions.Effort` → `SetEffort`。
- `internal/agent/agent_test.go`: `effortCompleter` と `TestRunPassesEffort`。

## 2. Non-goals（後続）

- `ChatStream` の agent 配線（tool_calls デルタ集約、SSE からの usage → budget 反映）。
- model catalog の能力フラグ。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
