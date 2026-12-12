# CreateCode — T59「監査・管理画面（集約バックエンド）」実装計画

作成: 2026-10-12 / リポジトリ: `C:\src\createcode`
対象: 台帳 ID104（監査・管理画面, F5, P2, 発展, planned）

## 0. 背景

`audit` は tool_intent と run を一覧表示するが、監査・管理画面が必要とする集約
（run の status 内訳、ツール別の実行回数とエラー数、未確定 intent 数）を 1 回で返す口が無い
（ID104 planned）。

## 1. 目的

`internal/run.AdminSummary` を追加し、台帳の集約ビュー（status 別 run 数、intent 総数・エラー数・
未確定数、ツール別の回数とエラー数）を返す。画面・ダッシュボードの非 UI バックエンド。

## 2. Non-goals

- `cmd/createcode/main.go` の監査/管理コマンド・画面配線（integrator 所有）。
- 時系列グラフ・保存期間フィルタ（本 API は現時点の集約のみ）。
- UI そのもの。

## 3. 設計（`internal/run/admin.go`）

- `type ToolUsage struct { Tool string; Count, Errors int }`。
- `type AdminSummary struct { RunsByStatus map[string]int; TotalRuns, Intents, IntentErrors,
  PendingIntents int; Tools []ToolUsage }`（JSON タグ付き）。
- `(*Store).AdminSummary(ctx) (*AdminSummary, error)`:
  - `SELECT status, COUNT(*) FROM run GROUP BY status` → `RunsByStatus`・`TotalRuns`。
  - `SELECT COUNT(*), SUM(outcome='error'), SUM(outcome IS NULL) FROM tool_intent` → 総数・エラー・未確定。
  - `SELECT tool, COUNT(*), SUM(outcome='error') ... GROUP BY tool` → `Tools`（回数降順、同数は名前順）。
- 読み取りのみ。

## 4. 変更対象ファイル

- `internal/run/admin.go`（新規）
- `internal/run/admin_test.go`（新規）
- 本計画書

## 5. Check

- `gofmt -l .`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...`
- 追加テスト: `TestAdminSummaryEmpty` / `TestAdminSummary`（status 内訳・intent 集計・ツール順）。
- 回帰: 既存 `run` テスト緑。
