# T22 推論・実行予算（ID21）実装計画

作成日: 2026-10-12
対象: CreateCode リポジトリ `C:\src\createcode`（branch `review/createcode-current`、HEAD=`b9d4ed6`）

## 目的
ID21「推論・実行予算」（P0, F1）を実装する。既存でトークン予算（`CREATECODE_BUDGET` env + `Agent.SetBudget`、共有 TokenBudget は parallel/serve）は存在するが、以下が未対応:
1. 実行予算（エージェントの tool step 数上限）が固定 25（`defaultMaxSteps`）で設定不能。
2. トークン予算・ステップ上限が設定ファイル（`budget.tokens` / `budget.steps`）からは設定できない（env のみ）。
3. CLI `usage/help` に上記の案内が無い。

## 変更対象ファイル
- `internal/config/config.go` — `Config.BudgetTokens` / `Config.BudgetSteps` を追加し `ResolveProfileFor` で env → `profile.<name>.budget.tokens|steps` → top-level `budget.tokens|steps` → 既定0 の優先順で解決。
- `internal/agent/agent.go` — `SetMaxSteps(n int)` を追加（>0 のときのみ上書き）。
- `cmd/createcode/main.go` — `runCmd` / `chatCmd` / `runDueSchedules` で `budgetFromEnv()` のみに依った設定を `cfg.BudgetTokens/SetMaxSteps` に置換（並列 `parallelCmd` の共有予算は `budgetFromEnv()` のまま）。`runSubagent` に `cfg.BudgetSteps` の適用を追加（トークンは共有プール設計のため並列子には per-agent 予算を入れない）。usage/help に `budget.tokens` / `budget.steps` / `CREATECODE_STEPS` を追記。
- `cmd/createcode/serve.go` — serve の per-agent 設定を同様に cfg ベースへ。
- テスト: `internal/config/config_test.go`（budget 解決: env/project/profile 優先、0 既定）、`internal/agent/agent_test.go`（`SetMaxSteps` 超過でエラー）。

## 手順
1. config に budget 解決＋テスト。
2. agent に `SetMaxSteps`。
3. main.go / serve.go の適用箇所を cfg ベースに置換＋help 追記。
4. Check: `gofmt -l .` / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 全緑。
5. CLI スモーク（`CREATECODE_STEPS=0` の既定、設定ファイルの `budget.steps`、トークンは既存 env と同値であること）。
6. 独立レビュー（別コンテキスト）→ 台帳 ID21 planned→implemented / plan 追記 → コミット → push → CI 確認。

## Check 方法
- `go test -count=1 ./...` 全パッケージ緑。
- CLI: 一時プロジェクト config に `budget.steps=2` を書き、ループする stub エージェント（モックプロバイダ）で step 超過エラーを確認（agent テストで担保）。
- `createcode config` 表示・`env` に影響がないこと（回帰確認）。