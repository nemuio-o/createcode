# CreateCode — T6「データ保全と監査」実装計画（ID99 操作ログ）

作成: 2026-10-11 / リポジトリ: `C:\src\createcode`
対象ブランチ: `review/createcode-current`（基点 commit `d047240` = T5 完了）

## 0. 背景

ロードマップ T1–T5 完了。T6 は ID99/103/107/113/124/128/130 を含む。本ターンはローカルで証明でき、かつ欠落が明確な **ID99 操作ログ** を実装する（他は partial 維持）。

## 1. 目的（T6 / ID99）

| ID | 機能 | 現状 | 本ターン |
|----|------|------|----------|
| 99 | 操作ログ | partial（台帳 `run`/`tool_intent` に記録はあるが閲覧手段が無い） | 監査台帳を閲覧する `audit` コマンド＋`run.ListIntents` を追加 → implemented |
| 103 | ユーザー認証・ローカルAPI保護 | partial（serve は loopback・build に Bearer 必須、既存） | partial 維持 |
| 107 | データ送信・プライバシー管理 | partial（`export`/`import`/backup 既存） | partial 維持 |
| 113 | エクスポート・削除・保持設定 | partial | partial 維持 |
| 124 | 異常終了後の復旧 | partial（`reconcile`/`orphans` 既存） | partial 維持 |
| 128 | ファイル内検索・横断置換 | partial | partial 維持 |
| 130 | ストレージ・キャッシュ管理 | partial（`storage` 既存） | partial 維持 |

## 2. Non-goals

- serve の認証強化（ID103）、secret redaction（ID98/107）、削除/保持 UI（ID113/130）。
- UI/TUI。

## 3. 設計

- `internal/run`: `Intent` 型と `ListIntents(ctx, sessionID, limit)`（新しい順、session でフィルタ可、列は `tool_intent` の `id/run_id/session_id/tool/outcome/started_at/ended_at`）。
- CLI `audit [--limit N] [--session ID] [--json]`: 操作ログ（tool intent）と直近 run を表示。読み取り専用。`--json` は機械可読。
- 併せて T5 レビュー [P2] を解消: deny チェックを `Agent.execTool` から `runTool` の台帳 `Intent`/`hooks.PreTool` の**前**へ移動（deny されたツールは intent 行を作らず hook も発火しない）。

## 4. 変更対象ファイル

- `internal/run/run.go`（`Intent`/`ListIntents`）＋ `plan_test.go`
- `cmd/createcode/main.go`（`audit` コマンド、usage）
- `internal/agent/agent.go`（deny チェック位置）、`agent_test.go`
- `docs/archive/createcode-trace-136.csv`（ID99）、`docs/archive/createcode-plan-2026-10.md`、本計画書

## 5. Check

- `gofmt -l .`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...`
- 追加テスト: `run.TestListIntents`（記録→一覧、session フィルタ、outcome）、`agent.TestDeniedToolRecordsNoIntentOrHook`。
- 回帰: `TestRunRecordsLedgerForTrackedTools`、`TestPolicyDeniesNonApprovalTool`。

## 6. 結果（実測）

- `run.ListIntents` と `audit` コマンドを追加。`agent` の deny チェックを `runTool` の台帳/hook 前へ移動（T5 レビュー P2 解消）。
- Test: `run.TestListIntents`（記録→一覧・session フィルタ・outcome）、`agent.TestDeniedToolRecordsNoIntentOrHook`。回帰 `TestRunRecordsLedgerForTrackedTools` 緑。
- Check（実測）: `gofmt -l .` 空 / `go build ./...` 0 / `go vet ./...` 0 / `go test -count=1 ./...` FAIL なし。

