# CreateCode — T9「並列エージェント」実装計画（ID28 結果の集約）

作成: 2026-10-12 / リポジトリ: `C:\src\createcode`
対象ブランチ: `review/createcode-current`（基点 commit `6cf3bc2`）

## 0. 背景

`parallel` は各タスクの結果を人間向けに1行ずつ表示するだけで、機械可読な集約（件数・合計トークン・順序）を出力しない。CI/自動化が結果を parse しづらく、ID28「結果の集約」は partial。

## 1. 目的（T9 / ID28）

| ID | 機能 | 現状 | 本ターン |
|----|------|------|----------|
| 28 | 結果の集約 | partial | `parallel.Aggregate`＋`parallel --json` で集約レポートを出力 → implemented |
| 25/26/27/30 | 並列調査/実装/親子/衝突 | partial | 維持 |

## 2. Non-goals

- 親↔子 run の永続状態機械統合（partial の根拠、別途）。
- 自動マージ/PR、worktree の自動削除。

## 3. 設計

- `internal/parallel`:
  - `Summary` 型（JSON タグ付き）: `total`, `counts`（status 別）, `total_tokens`, `ids`（昇順）。
  - `Aggregate(results map[string]Result) Summary` を追加。既存 `Summarize` は維持。
- `cmd/createcode/main.go`:
  - `parallel` に `--json` フラグを追加。指定時は集約レポート（`tasks`＋`summary`＋`conflicts`＋`worktrees`＋`usage_incomplete`）を JSON で stdout に1回出力。非指定時は従来の人間向け出力＋末尾に `summary:` 行を追加。
  - 集約レポート構築を `buildParallelReport`（純関数）に切り出してテスト可能にする。終了コード（非 done>0 または usage 不明で非ゼロ）は不変。

## 4. 変更対象ファイル

- `internal/parallel/parallel.go`（`Summary`/`Aggregate`）＋ `parallel_test.go`
- `cmd/createcode/main.go`（`--json`、report 構築）
- `cmd/createcode/parallel_test.go`
- `docs/archive/createcode-trace-136.csv`（ID28）、`docs/archive/createcode-plan-2026-10.md`、本計画書

## 5. Check

- `gofmt -l .`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...`
- 追加テスト: `parallel.TestAggregate`（件数・合計トークン・昇順・空）、`main.TestBuildParallelReport`（status/ブロック理由/エラー/worktree/conflicts/usage_incomplete の集約）。

## 6. 結果（実測）

- `parallel.Summary` / `parallel.Aggregate`（件数・合計トークン・昇順 ID）を追加。
- `parallel --json` を追加。`buildParallelReport` で `tasks`（status/block_reason/tokens/duration_ms/error/worktree）＋`summary`＋`conflicts`＋`worktrees`＋`usage_incomplete` を集約。非 JSON 時は末尾に `summary: done=.. failed=.. blocked=.. cancelled=.. tokens=..` を追加（従来出力は維持）。終了コードは不変。
- Test: `parallel.TestAggregate`（件数/合計/昇順/空）、`main.TestBuildParallelReport`（集約）。
- Check（実測）: `gofmt -l .` 空 / `go build ./...` 0 / `go vet ./...` 0 / `go test -count=1 ./...` FAIL なし。
