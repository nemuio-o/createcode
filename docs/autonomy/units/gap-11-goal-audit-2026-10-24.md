# GAP-11 ゴール完了の独立監査（fail-closed） 2026-10-24

## 目的

エージェントの「完了しました」や `--done` コマンドの成功だけでゴール達成を確定せず、独立した検証コマンド群の全件成功を完了条件にする。監査仕様が無い場合は未達成として扱い、証拠が無ければ完了にしない（fail-closed）。UI（`desktop/**`、UI 契約ドキュメント）は変更しない。

## 変更ファイル

新規:

- `internal/audit/audit.go`: `Spec` / `Check` / `Run` / `Result`、全チェック実行、タイムアウト、終了コード判定、末尾 50 行保持、秘密環境変数値のマスク。
- `internal/audit/audit_test.go`: 全件成功、1 件失敗でも残りを実行、タイムアウト、コマンド不在、負の `expect_exit`、秘密マスク（stdout/stderr）、50 行、Cwd、コンテキスト取消、JSON 読み込み、インライン JSON。
- `cmd/createcode/run_audit.go`: CLI 監査仕様の読み込み（JSON ファイル / インライン JSON / `--audit-cmd`）、イベント永続化、stderr ログ、要約。
- `cmd/createcode/run_audit_test.go`: `--done` のみは provider 呼び出し前に失敗、成功時のイベント、監査失敗時の実行失敗とイベント、`--audit` のみは拒否、インライン JSON。
- `docs/autonomy/units/gap-11-goal-audit-2026-10-24.md`: 本書。

変更:

- `cmd/createcode/main.go`: `--audit` / `--audit-cmd` の解析、`--done` と監査の結合、`--json` の成功・失敗双方に `audit` を追加、イベント記録失敗を fail-closed 化、ヘルプ更新。
- `cmd/createcode/modes_test.go`、`cmd/createcode/resume_test.go`、`cmd/createcode/run_json_test.go`: 既存の `--done` テストへ監査仕様を追加し、JSON に監査結果が入ることを検証。

## 仕様との対応

- `Run` は全チェックを実行し、1 件でも失敗・タイムアウト・起動不能なら `Passed=false`。空のチェック一覧も失敗。
- stdout / stderr は末尾 50 行を保持。各 1 MiB を上限に保持し、末尾のみ残す。
- `_KEY` / `TOKEN` / `PASSWORD` を含む環境変数名の値を `***` に置換する。stdout、stderr、起動エラー、コマンド引数の表示にも適用する。空でない値は長さによらずマスクする（短い値は証拠を過剰に置換し得るが、漏洩を避ける方を優先）。
- `--done` は従来どおり完了コマンドだが、その成功後に監査を実行し、監査が通った場合だけ完了とする。監査が無い `--done` はエージェント実行前にエラーにする。
- 監査結果は既存 events テーブルへ type `audit` で保存し、実際に監査した run の `run_id` / `goal` / `passed` / 各チェックを持つ。stderr にも 1 行で記録する。`--json` の成功・失敗の両方に `audit` と `audit_run_id` を含める。
- 監査結果のイベント保存に失敗した場合は、監査が通っていても run を失敗にし、`stop_reason` も `done` のままにしない（証拠が残せない完了は認めない）。

## コマンドと結果

| コマンド | 結果 |
| --- | --- |
| `gofmt -l internal/audit/audit.go internal/audit/audit_test.go cmd/createcode/run_audit.go cmd/createcode/run_audit_test.go cmd/createcode/main.go cmd/createcode/modes_test.go cmd/createcode/resume_test.go cmd/createcode/run_json_test.go` | 出力なし |
| `go vet ./...` | exit 0、出力なし |
| `go test ./internal/audit -count=1` | `ok ... 2.290s` |
| `go test ./cmd/createcode -run '^(TestRunAudit\|TestRunDoneWithoutAudit\|TestRunResume\|TestRunDone\|TestRunJSON)' -count=1 -timeout 900s` | `ok ... 32.783s` |
| `go test ./cmd/createcode -count=1 -timeout=900s` | `ok ... 424.204s` |
| `git diff --check` | exit 0（`core.autocrlf=true` による LF→CRLF 警告のみ） |
| 変更 8 ファイルの BOM / CRLF 実測 | BOM なし、CRLF なし |

`go.mod` / `go.sum` は未変更。外部依存の追加なし。

## 未実装 / 制約

- `--audit` の YAML は未対応。外部依存を増やさない制約に従い JSON のみ。ファイルパスとインライン JSON の両方を受ける。
- `--audit-cmd` は 1 コマンド = 1 チェック（繰り返し可）。既定タイムアウトは 300 秒で、チェック単位の変更は JSON の `timeout_sec` を使う。
- 監査仕様は run plan に永続化していない。`--resume` 時は `--audit` / `--audit-cmd` の再指定が必要で、無ければ fail-closed の専用エラーで停止する。
- CLI の各ターンは `agent.Run` が先に run 行を `completed` で閉じ、その後で外部監査を実行する。監査失敗時は最後の run 行を `failed` に修復するが、エージェント完了と監査の間でプロセスが落ちた場合は `completed` が残り得る。
- `serve` の `plan.Done` と `parallel` の `doneCmd` は従来の `core.DoneEvaluator` のままで、本単位の監査を通らない（CLI `run --done` が対象）。
- タイムアウト時は `WaitDelay` で出力パイプの待機を打ち切るが、Windows で子プロセスツリー全体を kill する保証はない。孫プロセスが一時的に残る可能性がある。
- 1 MiB を超える出力では、保持境界をまたぐ秘密値の前半が落ちた場合に完全なマスクを保証できない（末尾 50 行の実用範囲では通常問題にならない）。

## 次の一手

1. 監査仕様（解決済み JSON）を run plan に永続化し、`--resume` で再指定なしに同じ監査を使えるようにする。
2. `serve` / `parallel` のゴールループにも同じ監査ゲートを適用するか、対象外であることを API 契約に明記する。
3. 出力境界をまたぐ秘密値のストリーミング・マスクと、Windows のプロセスツリー終了を検討する。
4. 孫プロセスが出力パイプを保持するケースの CLI タイムアウト試験を追加する。
