# CreateCode — M1 slice 1: `chatCmd` unified onto `internal/core`

作成: 2026-10-13 / 対象: M1（実行パイプライン重複の core 化） / ブランチ: `parallel/a`

## 0. 背景

M0 で `internal/core`（run 制御・`NewAgent`・`BuildRegistry`）を整備し、run/serve の 2 経路を委譲した。
M1 は残る重複（`main.go` の chat/run-due/parallel など）を core へ一本化する。本スライスは `chatCmd`。

## 1. 変更

- `cmd/createcode/main.go` の `chatCmd`:
  - registry 構築（defaults＋TaskTool＋plugin＋read-only）を `core.BuildRegistry` に置換。
  - agent 構築＋設定（history/ledger/hooks/budget/steps/fallback/retries/compact）を `core.NewAgent` に置換
    （ledger は `run.New` 成功時のみ。chat は runID を使わないため `OnBegin` なし＝挙動不変）。

## 2. Non-goals（後続）

- `subAgentRunner`（read-only 固定の小さい agent.New）の core 化。
- run-due（`item.Mode != "build"` 条件）・parallel runner の統合。
- M2（API 基盤）。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- `cmd/createcode` 既存テスト緑（chat の対話フロー・入出力不変）。
