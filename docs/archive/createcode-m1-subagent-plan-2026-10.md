# CreateCode — M1 slice 2: sub-agent construction unified onto `internal/core`

作成: 2026-10-13 / 対象: M1（実行パイプライン重複の core 化） / ブランチ: `parallel/a`

## 0. 背景

M1 slice 1 で `chatCmd` を core 化した。残る重複に、read-only 固定の小さいサブエージェント構築が
2 か所（`subAgentRunner`、`runSubagent`）ある。

## 1. 変更

- `core.AgentOptions` に `SharedBudget agent.TokenBudget`（並行エージェント共有プール。nil なら未設定）を
  追加し、非 nil のとき `ag.SetSharedBudget` を適用。
- `cmd/createcode/main.go`:
  - `subAgentRunner`: `core.NewAgent`（read-only registry・BudgetSteps・Retries）に置換。
  - `runSubagent`: `core.NewAgent`（System=rules・SharedBudget・BudgetSteps・Fallback・Retries）に置換。
    共有 budget が非 nil のときのみ設定される挙動は不変。

## 2. Non-goals（後続）

- `runDueSchedules`（raw ledger `SetLedger`＋`mode != "build"` 条件）の統合は、RawLedger オプションを
  用意してから。
- parallel 実行の DAG／registry 統合（`mode != "build"` 条件差）。
- M2（API 基盤）。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- `cmd/createcode` 既存テスト緑（sub-agent・parallel の挙動不変）。
