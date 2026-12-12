# CreateCode — T4「リトライと予算上限」実装計画

作成: 2026-10-11 / リポジトリ: `C:\src\createcode`
対象ブランチ: `review/createcode-current`（基点 commit `44f8432` = T3 完了）

## 0. 背景

夜間無人実行のロードマップ（ChatGPT 25ターン計画）のうち T1–T3 完了。本書は **T4**。外部リソース（実LLM API/GitHub/Slack/CI/コンテナ）必須の検証は行わず、ローカル（fake provider・temp repo・SQLite）で証明できる範囲を implemented 化する。

## 1. 目的（T4）

| ID | 機能 | 現状 | 本ターンの扱い |
|----|------|------|----------------|
| 19 | 自動リトライ | partial | リクエスト失敗時に現行モデルへ自動リトライ（設定可能回数）→ implemented |
| 20 | リトライ上限 | partial | 上限を `CREATECODE_RETRIES` で設定化（既定 0）→ implemented |
| 21 | 推論・実行予算 | planned | 既存の `SetBudget`/共有 budget/`--max-turns`（T3）で部分実装。**partial のまま**（実行時間等の予算は未実装） |
| 22 | タスクサイズ別実行 | implemented | deterministic classifier/strategy exists and is now applied across CLI, HTTP, ACP, delegated, scheduled, parallel and GitHub prompt entry points. Evidence remains partial for desktop/Wails and classification quality. |

## 2. Non-goals

- 実行時間・トークン以外のリソース予算。
- 外部リソースが必須の検証。

ID22 originally sat outside this plan; its runtime wiring was completed in the 2026-11-04 follow-up recorded in `docs/archive/createcode-t45-tasksize-plan-2026-10.md`.

## 3. 設計

- `internal/agent`: `retries` / `attempts` を追加。`SetRetries(n)`（負値は 0 クランプ）。`loop` のリクエストエラー時に `attempts < retries` なら現行モデルで再試行し、尽きたら既存の fallback（1 回）、それも尽きたらエラーを返す。`Run` 冒頭で `attempts = 0`（per-run）。
- 既定 `retries=0` は従来動作（primary 失敗 → fallback 1 回）を**不変**に保つ。
- **有限の standalone budget（`CREATECODE_BUDGET`>0）併用時**: T1 のフェイルクローズ（利用量不明＝API エラー/応答欠落では追加消費しない）が優先されるため、最初の失敗で停止し `retries`/`fallback` は発火しない。これは**意図した安全側動作**（不明コストでの追加支出を防ぐ）。予算未設定時（既定）は retries/fallback が有効。
- CLI: `retriesFromEnv()`（`CREATECODE_RETRIES`, 既定 0, 負/不正は 0）を、agent を生成する `run`/`chat`/`schedule`（run-due）/`serve` の各箇所で `ag.SetRetries` として適用。
- 予算: 既存の per-run `SetBudget`（`CREATECODE_BUDGET`）と parallel の共有 budget を維持。継続回数の上限は `--max-turns`（T3）。

## 4. 変更対象ファイル

- `internal/agent/agent.go`（`retries`/`attempts`/`SetRetries`/`loop` 再試行）＋ `agent_test.go`
- `cmd/createcode/main.go`（`retriesFromEnv` と適用）、`cmd/createcode/serve.go`、`cmd/createcode/retries_test.go`
- `docs/archive/createcode-trace-136.csv`（ID11–17 反映＋ID19/20）、`docs/archive/createcode-plan-2026-10.md`、本計画書

## 5. Check

- `gofmt -l .`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...`
- 追加テスト: `TestRetriesThenSucceeds` / `TestRetryLimitRespected` / `TestRetriesThenFallback` / `TestRetriesZeroKeepsSingleFallback` / `TestRetriesFromEnv`
- 回帰: `TestRunFallsBackToSecondModel` / `TestFallbackAndBudgetResetPerRun` 緑。

## 6. T3 独立レビュー結果（別コンテキスト）

結論: **可（P0/P1 なし）**。P2 のみ（本ターンのスコープ外として記録）:
- serve の resume が保存済み `sessions.mode` を再利用しない（既定 plan 固定）。
- resume 時に明示 `--mode` を渡しても `sessions.mode` を更新しない。
- `--done` は ws.Root を cwd にするのみ（`cd ..` で外に出られる）＋承認を経由しない（ユーザー指定コマンド）。
- 自動継続は turn 毎に budget がリセットされ、集約キャップにはならない（`--max-turns` が上限）。
- `agents add --mode bogus` を保存時に検証しない（実行時に拒否）。

## 7. 結果（実測）

- 後述の Check 節に実測を追記。
