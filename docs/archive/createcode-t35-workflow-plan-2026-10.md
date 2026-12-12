# T35 ワークフロー保存（ID86）実装計画

作成日: 2026-10-12
対象: CreateCode リポジトリ `C:\src\createcode`（branch `review/createcode-current`）

## 目的
ID86「ワークフロー保存」（P1, F7, 現状 planned）を implemented にする。よく使うコマンド列を名前付きワークフローとして `.createcode/workflows/<name>.json` に保存し、`createcode workflow run <name>` で順に実行（`--dry-run` で確認）。ローカル（一時ディレクトリ＋実シェル）で完全に検証可能。

## 変更対象ファイル
- `internal/workflow/workflow.go`（新規）— `Workflow{Name,Steps}`、`Dir`/`Save`/`Load`/`List`、名前検証。
- `internal/workflow/workflow_test.go`（新規）— Save/Load/List の e2e、不正名、未検出。
- `cmd/createcode/workflow.go`（新規）— `workflowCmd`（list/show/save/rm/run）。
- `cmd/createcode/workflow_test.go`（新規）— 各サブコマンドの e2e（一時ディレクトリ・実シェル）。
- `cmd/createcode/main.go` — dispatch に `case "workflow":`、usage/help 追記。
- `docs/archive/createcode-t35-workflow-plan-2026-10.md`（本ファイル）。

## 仕様
- 保存場所: `<root>/.createcode/workflows/<name>.json`（JSON: `{"name":...,"steps":[...]}`）。`name` は `^[A-Za-z0-9][A-Za-z0-9._-]*$`。
- `createcode workflow list [--cwd DIR]` → 名前をソートして 1 行ずつ（0 件は `no workflows` を stderr）。
- `createcode workflow show <name> [--cwd DIR]` → 番号付きで step を stdout。未検出はエラー。
- `createcode workflow save <name> <step>... [--cwd DIR]` → step を 1 つ以上必須。上書き保存（既存名も置換）。保存先パスを stdout に表示。
- `createcode workflow rm <name> [--cwd DIR]` → 削除。未検出はエラー。
- `createcode workflow run <name> [--cwd DIR] [--dry-run] [--yes]` → step を順に `tool.RunShellEnv` で実行し、各出力を表示。**最初の失敗で停止**しその step 番号を含むエラー。`--dry-run` は実行せず step を表示。`--dry-run` 以外は `--yes` 必須（無ければ usage エラー）。
- 未知サブコマンド・未知フラグ・値欠落は usage エラー。
- `run` の step はプロセス環境で実行（`extra=nil`）。機密サニタイズは `isolate` の責務であり本コマンドでは行わない（明示コマンド）。

## 手順
1. `internal/workflow` を実装（`os`/`encoding/json`/`sort`/`regexp`。欠落 dir は空扱い）。
2. `cmd/createcode/workflow.go` に `workflowCmd` を追加（`tool.RunShellEnv` を使用）。
3. dispatch・usage/help 更新。
4. テスト（workflow の Save/Load/List、cmd の list/show/save/rm/run(--dry-run/--yes ゲート/成功/失敗)）。
5. Check: `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -timeout 120s -count=1 ./...` 全緑。
6. CLI スモーク: 一時プロジェクトで `workflow save w "echo a" "echo b"` → `list`/`show`/`run --dry-run`/`run --yes`（実実行）/`run`（--yes 無し→error）。
7. 独立レビュー → 台帳 ID86 planned→implemented / plan 追記 → コミット → push → CI 確認。

## Check 方法
- `go test -timeout 120s -count=1 ./...` 全緑。
- `internal/workflow` テストが Save→List/Load を実ファイルで検証。
- `cmd.TestWorkflowCmd*` が一時ディレクトリで保存/一覧/表示/削除/実行（dry-run と実実行、`--yes` ゲート、失敗時停止）を検証。

## Non-goals
- step 間の変数・条件分岐・並列実行（逐次実行のみ）。
- 保存の暗号化・共有・リモート同期。
- 任意の createcode サブコマンドの再帰実行（step はシェルコマンド文字列）。
- `schedule`（時刻起動）との連携。
