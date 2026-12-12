# Goal継続（`run --resume`）実装計画 2026-10

## 目的

アプリ側で Goal の試行を安全に継続できるようにする。ターン上限で停止した Goal（`status=failed` / `stop=max-turns`）だけを対象に、記録済みの goal / done / cwd / session を引き継いで新しい試行 Run を子 Run として開始する。不明 outcome（`interrupted_unknown`、未決着 Intent、有効 lease）は再開を拒否し、再実行しない。

## 背景

Cycle 9〜42 で、done ゲート、ターン上限、lost-response の unknown 分類、復旧分類は実装・検証済み。一方で、ターン上限で止まった Goal を続ける手段が CLI になく、ユーザーは goal / done を手入力で再指定するしかない。その経路は不明 outcome の Run を誤って再実行し得るため、アプリ側の事前条件検査を持つ resume を用意する。

## 変更対象ファイル

- `cmd/createcode/main.go`: run サブコマンドに `--resume <runID>` を追加。事前条件検査の呼び出し、再開プロンプト、`ParentRunID` 設定、usage 更新
- `cmd/createcode/run_control.go`: 再開計画の読み込みと fail-closed 検査（`loadResumePlan`）
- `cmd/createcode/resume_test.go`（新規）: 再開成功 / 完了済み拒否 / 不明 outcome 拒否
- `internal/run`: 変更なし（`GetRun`・`ListIntentsByRun`・`Live()` で検査可能）

`cmd/createcode/modes_test.go` は他ワークストリームが編集中のため触らない。テストは新規ファイルに置く。

## 手順

1. `runCmd` で `--resume` を解析する。`--resume` と prompt / `--goal` / `--done` / `--session` / `--agent` / `--cwd` / `--template` / `--include` の同時指定はエラー（完了条件・作業場所のすり替え防止）。`--max-turns` と `--mode` は上書きとして許可。
2. `--resume` 指定時は `ledger.GetRun` で再開元を読む。以下のいずれかなら拒否して終了する: Run が無い / `goal` か `done_cmd` が空 / `status` が `running` または `interrupted_unknown` / 未決着 Intent がある / `status=completed` / `stop_reason != max-turns`。`process_lease` は status が `running` である限り有効なので別途の lease 検査は置かない。
3. 再開内容は記録値を使う: `session_id`、`goal`、`done_cmd`、`cwd`（run 行に cwd が無い CLI 実行では session の cwd を使う）。`max_turns` は `--max-turns` 指定時のみ上書き（未指定なら記録値）。`mode` は記録値があれば使い、無ければ session の mode。prompt は「前回はターン上限で停止した」旨の固定文にし、既存の `objectivePrompt(goal, ...)` が goal を前置する。
4. `core.AgentOptions.ParentRunID` に再開元 Run ID を渡す。既存の親子台帳を再利用し、スキーマ変更は行わない。
5. 成功判定は従来どおり done ゲート。未達なら `ErrGoalIncomplete` と `failed` 記録も従来どおり。
6. `status` は既存の goal / turns / stop 表示で足りるため変更しない。

## 安全条件

- 不明 outcome は再開しない（fail-closed）。`--session` による手動再実行の既存挙動は変えない。
- done コマンドは記録値を再利用し、resume 時に差し替えさせない。
- cwd は記録値固定（run 行 → session 行の順。別ディレクトリでの done 判定を防ぐ）。

## Check方法

- 追加テスト: 成功（1回目は max-turns、2回目で done。子 Run の `parent_run_id` が再開元、turns は新予算で数え直し）/ 完了済み拒否 / `interrupted_unknown` 拒否 / 未決着 Intent 拒否（拒否系はいずれも provider 呼び出し 0 回）
- `gofmt -l cmd/createcode/main.go cmd/createcode/run_control.go cmd/createcode/resume_test.go`
- `go test ./cmd/createcode -run 'Resume' -count=3 -timeout=300s`
- `go vet ./...`
- `go test ./... -p 1 -count=1 -timeout=600s`（async-agent 経由）
- 既存の Goal/Done 系と `internal/run` 全テストの回帰

## スコープ外

serve / HTTP の resume、desktop UI、不明 outcome の解決（remote status query）、自動リトライ、他プロジェクト。

## リスク

同一ワークツリーで UI 作業が進行中。触るのは `cmd/createcode/main.go` と新規 `cmd/createcode/resume_test.go` に限定し、UI ファイル・`modes_test.go`・監査ログへは書き込まない（監査ログは結果確定後に追記）。

## 実施結果（2026-10-24）

- 実装: `run --resume <runID>`（`cmd/createcode/main.go`）、`loadResumePlan`（`cmd/createcode/run_control.go`）、`cmd/createcode/resume_test.go`
- テスト: `TestRunResumeContinuesAfterTurnLimit` / `TestRunResumeRejectsCompletedGoal` / `TestRunResumeRejectsUnsafeRuns`（3 テスト、`-count=3` で 9 回すべて PASS、7.581s）
- ゲート（async-agent `j-20261024012226-0c52`, exit 0）: `gofmt -l` 出力 0 / `go vet ./...` 0 / `go test ./... -p 1 -count=1 -timeout=600s` 全 40 パッケージ ok（`cmd/createcode` 166.838s）
- 触っていないファイル: `desktop/frontend/**`、`cmd/createcode/modes_test.go`、`docs/autonomy/goal-loop-audit-2026-10-23.md`（他ワークストリームの変更をそのまま残した）
