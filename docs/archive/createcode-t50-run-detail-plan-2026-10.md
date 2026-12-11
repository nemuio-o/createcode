# CreateCode — T50「実行状態の詳細表示」実装計画

作成: 2026-10-12 / リポジトリ: `C:\src\createcode`
対象: 台帳 ID10（実行状態の詳細表示, F0, P0, MVP必須, partial）

## 0. 背景

`internal/run` は `ListRuns` で run の一覧（status/goal/turns/stop_reason）と `ListIntents` で
セッション単位の操作ログを返すが、1 run の詳細（特定 run の取得、その run の tool_intent、所要時間、
未確定 intent 数、ツール別回数）をまとめて取得する口が無い。`status` 表示の詳細化ができない
（ID10 partial）。

## 1. 目的

`internal/run` に 1 run 単位の詳細取得 API を追加する。`status <runID>` 相当の詳細表示を
integrator が配線できるようにする。

## 2. Non-goals

- `cmd/createcode/main.go` の `status` 表示配線（integrator 所有）。
- live（プロセス内実行中）状態との突合（`LiveRegistry` は別途。本 API は台帳の読み取りのみ）。
- JSON スキーマの安定保証（CLI の表示用）。

## 3. 設計（`internal/run/status.go`）

- `runColumns` 定数（run の SELECT 列。`scanRun` と一致）と `rowScanner` インタフェース、`scanRun` を
  `run.go` から分離して共有。
- `(*Store).GetRun(ctx, runID) (*Run, error)`: 1 run を取得。存在しない場合は `(nil, nil)`。
- `(*Store).ListIntentsByRun(ctx, runID, limit) ([]Intent, error)`: 特定 run の tool_intent。
  `listIntents(column, value, limit)` に一般化（`ListIntents` は session フィルタのまま）。
- `type RunDetail struct { Run; Intents []Intent; Duration int64; Pending int; ToolCounts map[string]int }`
  （JSON タグ付き）。
- `(*Store).RunDetail(ctx, runID) (*RunDetail, error)`: run が無ければ `(nil, nil)`。
  `Duration` は終了済み run の `ended-created`（未終了/不明は 0）、`Pending` は outcome 未記録 intent 数、
  `ToolCounts` はツール別回数。

## 4. 変更対象ファイル

- `internal/run/run.go`（`runColumns`/`scanRun` を使うよう `listRuns` を整理、`ListIntents` を一般化）
- `internal/run/status.go`（新規）
- `internal/run/status_test.go`（新規）
- 本計画書

## 5. Check

- `gofmt -l .`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...`
- 追加テスト: `TestGetRun` / `TestListIntentsByRun` / `TestRunDetail`。
- 回帰: `TestListIntents` / `TestListRunsBySession` / `TestBeginChildLinksParent` 緑。
