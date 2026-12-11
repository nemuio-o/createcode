# CreateCode — T49「親子タスク管理」実装計画

作成: 2026-10-12 / リポジトリ: `C:\src\createcode`
対象: 台帳 ID27（親子タスク管理, F6, P1, partial）

## 0. 背景

`internal/parallel` は DAG を実行するが、親 run と子 run の関係は永続化されず、`docs/archive/createcode-plan-2026-10.md`
の「partial の根拠」に「親↔子 run の永続状態機械の完全統合（parallel 実行時に run/lease を親 run で
ラップしない）」とある。台帳 ID27 を partial から前進させる。

## 1. 目的

`internal/run` の run 台帳に親子関係を永続化し、親 run から子 run を列挙・集計できるようにする。

## 2. Non-goals

- `cmd/createcode/main.go` の parallel/queue 実行経路での `BeginChild` 配線（integrator 所有）。
- 親 run の状態を子から自動集約して終了させる状態機械（リスト＋集計 API まで）。
- worktree の自動マージ（別項目・worker B）。

## 3. 設計（`internal/run/run.go`）

- `run` テーブルに `parent_run_id TEXT NOT NULL DEFAULT ''` を追加（新規 DB の CREATE と、既存 DB 向けの
  追加型 ALTER の両方。既存行は `''`＝トップレベル）。
- `Run.ParentRunID` フィールドを追加し、`ListRuns`/`ListRunsBySession` の SELECT/Scan に含める
  （列順は struct 順）。内部 `listRuns(column, value, limit)` に一般化（`column` はコード固定リテラル）。
- `(*Store).BeginChild(ctx, sessionID, parentRunID)` を追加（`Begin` は `begin(ctx, sessionID, "")` に委譲）。
- `(*Store).ListChildRuns(ctx, parentRunID, limit)` と `(*Store).ChildCounts(ctx, parentRunID)` を追加
  （status 別件数）。

## 4. 変更対象ファイル

- `internal/run/run.go`
- `internal/run/child_test.go`（新規）
- 本計画書

## 5. Check

- `gofmt -l .`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...`
- 追加テスト: `TestBeginChildLinksParent` / `TestListChildRunsFilters` / `TestChildCounts`。
- 回帰: 既存 `TestListRunsBySession` / `TestFinishRecordsCancelled` / `run.TestBeginIntentFinish` 緑。
