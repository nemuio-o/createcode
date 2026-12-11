# CreateCode — M1 slice 3: `runDueSchedules` unified onto `internal/core`

作成: 2026-10-13 / 対象: M1（実行パイプライン重複の core 化） / ブランチ: `parallel/a`

## 0. 背景

M1 slice 1/2 で chat とサブエージェント構築を core 化した。残る `runDueSchedules`（予約実行）は agent を
**raw ledger**（`ag.SetLedger(ledger, sessionID)`、`LiveStore` でない）で構成する点が他と異なる。

## 1. 変更

- `core.AgentOptions` に `RawLedger agent.Ledger` を追加。設定時は `Ledger` より優先し、ライブ registry を
  介さず直接 `ag.SetLedger` する（`LiveStore` を使わない経路の挙動を維持）。
- `cmd/createcode/main.go` の `runDueSchedules`: agent 構築＋設定（history/raw ledger/hooks/budget/steps/
  fallback/retries/compact）を `core.NewAgent` に置換。`run.New` 成功時のみ ledger を渡す挙動は不変。

## 2. Non-goals（後続）

- registry の `mode != "build"`（run-due/parallel）と `agent.ReadOnly(mode)` の条件差の統合（M1 残り）。
- parallel 実行 DAG の core 化。
- M2（API 基盤）。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- `cmd/createcode` 既存テスト緑（予約実行の挙動不変）。
