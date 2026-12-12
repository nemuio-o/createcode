# CreateCode — M0 slice 2: agent construction delegated to `internal/core`

作成: 2026-10-13 / 対象: M0（internal/core 足場） / ブランチ: `parallel/a`

## 0. 背景

M0 slice 1 で run 制御を `internal/core` に移設した。本スライスは M0 の残り: **エージェント構築の
重複**（`main.go` の run 経路・`serve.go` の `runPromptCore`）を `core.NewAgent` に一本化する。挙動不変。

## 1. 設計

- 新規 `internal/core/agent.go`: `AgentOptions{Client,Model,System,Registry,Approver,History,SessionID,
  Ledger,Live,Cancel,OnBegin,Hooks,BudgetTokens,BudgetSteps,Fallback,Retries,Compact}` と
  `NewAgent(opts) *agent.Agent`。`agent.New` の後に history・ledger（`run.LiveStore`）・hooks・
  budget/steps・fallback・retries・compact を同一順序で適用（両経路の現行順を維持）。
- registry・system プロンプト・approver・session/history/checkpoint は呼び出し側が用意（CLI と serve で
  異なるため。M1 で registry 構築も統合予定）。

## 2. 変更

- 新規 `internal/core/agent.go` / `internal/core/agent_test.go`。
- `cmd/createcode/main.go`（run 経路, 608-629）と `cmd/createcode/serve.go`（`runPromptCore`, 482-498）を
  `core.NewAgent` 呼び出しに置換。import に `internal/core` を追加。

## 3. Non-goals（後続）

- registry/system/approver 構築の core 化（M1 の6重複統合）。
- API/イベント基盤（M2/M3）。

## 4. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規 `core` テスト: テキスト応答の run と、ledger 指定時に run 行が記録されること。
