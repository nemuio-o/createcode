# T37 実行・タスク・ログの横断表示（ID108）実装計画

作成日: 2026-10-12
対象: CreateCode リポジトリ `C:\src\createcode`（branch `review/createcode-current`）

## 目的
ID108「セッション・タスク・ログの確認」（partial, F5）を implemented にする。run（実行）・tool intent（操作ログ）・job（タスクキュー）を 1 つの時系列ビューにまとめて表示する `createcode logs` を追加し、セッション単位で絞り込めるようにする。読み取り専用・ローカル（SQLite）で完全に検証可能。

## 変更対象ファイル
- `cmd/createcode/logs.go`（新規）— `logsCmd` と `collectLogs(ctx, st, sessionID, limit)`。
- `cmd/createcode/logs_test.go`（新規）— 一時 DB で run/intent/job を作り、統合表示・絞り込み・`--json`・limit を検証。
- `internal/run/run.go` — `ListRunsBySession(ctx, sessionID, limit)` を追加（`ListRuns` は内部ヘルパへ委譲。セッション絞り込みを SQL 側で行うため）。
- `internal/run/run_test.go` — `TestListRunsBySession`。
- `cmd/createcode/main.go` — dispatch に `case "logs":`、usage/help 追記。
- `docs/archive/createcode-t37-logs-plan-2026-10.md`（本ファイル）。

## 仕様
- `createcode logs [--limit N] [--session ID] [--json]`
  - `--limit`（既定 20、1 以上。不正・0 以下はエラー）。`--session` で run/intent/job をそのセッションに限定。`--json` は配列で出力。未知フラグはエラー。
  - 収集: `run.ListRunsBySession(ctx, sessionID, limit)`（セッション絞り込みは SQL 側）／`run.ListIntents(ctx, sessionID, limit)`／`run.ListJobs(ctx, "")`（セッション指定時はメモリで絞る）。
  - 各エントリは `{time(ms), kind, session_id, detail}` に正規化し、**時刻降順 → limit 件**。
    - run: `status=<status> turns=<n> goal=<先頭 60 rune or (none)>`
    - intent: `tool=<tool> outcome=<outcome>`
    - job: `status=<status> prompt=<先頭 60 rune>`
  - テキスト: `YYYY-MM-DD HH:MM:SS  <kind>  <session>  <detail>`（kind は run/intent/job）。0 件は `no activity`（stderr）。
- 読み取り専用（run/job/session のデータを変更しない。`session.Open`/`run.New` のスキーマ migrate は既存 CLI と同様に実施しうる）。
- DB は `session.DefaultPath()`→`session.Open`。run データは `run.New(st.DB())`（既存 DB 前提。テーブルが無い場合は migrate が作る＝読み取り専用の意図からは逸脱するが、`logs` はセッション DB と同居する）。

## 手順
1. `logs.go`: `logsCmd`（引数解析→store→collectLogs→表示/JSON）と `collectLogs`。
2. dispatch・usage/help 更新。
3. テスト（統合表示、`--session` 絞り込み、`--limit`、`--json`、エラー経路）。
4. Check: `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -timeout 120s -count=1 ./...` 全緑。
5. CLI スモーク: 一時 DB に session＋job（＋可能なら run/intent）を作り `logs` を実行。
6. 独立レビュー → 台帳 ID108 partial→implemented / plan 追記 → コミット → push → CI 確認。

## Check 方法
- `go test -timeout 120s -count=1 ./...` 全緑。
- `cmd.TestLogsCmd` が一時 DB（`CREATECODE_DB`）で run/intent/job を作り、統合・絞り込み・limit を実データで検証。

## Non-goals
- リアルタイム監視・フォロー（`--follow`）は対象外。
- 会話本文の全文表示（詳細は `sessions`/`search` の範囲）。
- run/job の状態変更（読み取り専用）。
- ログの永続化形式の変更。
