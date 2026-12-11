# T44 セッションのゴミ箱・復元（ID116）実装計画

作成日: 2026-10-12
対象: CreateCode リポジトリ `C:\src\createcode`（branch `review/createcode-current`）

## 目的
ID116「削除済みセッションのゴミ箱・復元」（P1, F5, 現状 planned）を implemented にする。セッションを**ゴミ箱へ移動（ソフト削除）**し、一覧から隠す／復元する／完全削除する操作を追加する。既存の `delete`（ハード削除）は後方互換のまま維持。ローカル（一時 DB）で完全に検証可能。

## 変更対象ファイル
- `internal/session/store.go` — `ErrSessionNotFound`、`trashed_sessions` テーブル（migrate）、`SetTrashed`/`Untrash`/`ListTrashedSessions`/`PurgeTrashed`、`ListSessions` から trashed を除外。
- `internal/session/store_test.go` — `TestTrashAndRestore`（移動・一覧除外・復元・完全削除・存在しない id）。
- `cmd/createcode/main.go` — `delete <id> [--trash]`（`--trash` でゴミ箱へ）、`trash [list]` / `trash restore <id>` / `trash empty [--yes]`、dispatch・usage 更新。
- `cmd/createcode/trash_test.go`（新規）— `delete --trash`→`trash` 一覧→`restore`→`empty` の一連と、`--yes` ゲート。
- `docs/archive/createcode-t44-trash-plan-2026-10.md`（本ファイル）。

## 仕様
- データ: `trashed_sessions(session_id TEXT PRIMARY KEY, trashed_at INTEGER NOT NULL)`（追加のみ。既存テーブルは変更しない）。
- `ListSessions` は `WHERE archived=0 AND id NOT IN (SELECT session_id FROM trashed_sessions)`（ゴミ箱を既定で隠す）。`GetSession` はそのまま（trash 済みも取得可）。
- `SetTrashed(id)`: セッションが存在すればゴミ箱へ移動（`INSERT OR REPLACE ... SELECT`）。存在しなければ `ErrSessionNotFound`。
- `Untrash(id) (int64, error)`: ゴミ箱から削除（復元）。戻り値 0 は未収容。
- `ListTrashedSessions()`: ゴミ箱内のセッション（ListSessions と同じ並び）。
- `PurgeTrashed() (int64, error)`: ゴミ箱内セッションを完全削除（メッセージは FK CASCADE）。件数を返す。
- CLI:
  - `createcode delete <id>`（従来どおりハード削除）／`createcode delete <id> --trash`（ゴミ箱へ移動）。
  - `createcode trash [list]` → ゴミ箱内を表示（0 件は `trash is empty` stderr）。
  - `createcode trash restore <id>` → 復元（未収容はエラー）。
  - `createcode trash empty [--yes]` → 完全削除（`--yes` 必須。件数を表示）。
  - 未知サブコマンド・値欠落・`--cwd` 不使用（DB グローバル）。

## 手順
1. `internal/session` にテーブルとメソッドを追加、`ListSessions` を更新。
2. `cmd/createcode` に `delete --trash` と `trash` サブコマンド、dispatch・usage。
3. テスト（store、cmd）。
4. Check: `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -timeout 120s -count=1 ./...` 全緑。
5. CLI スモーク: 一時 DB で `delete --trash`→`trash`→`trash restore`→`delete --trash`→`trash empty --yes`。
6. 独立レビュー → 台帳 ID116 planned→implemented / plan 追記 → コミット → push → CI 確認。

## Check 方法
- `go test -timeout 120s -count=1 ./...` 全緑。
- `session.TestTrashAndRestore` が移動・除外・復元・完全削除を実 DB で検証。
- `cmd.TestTrashCmd` が `delete --trash`→一覧→復元→完全削除と `--yes` ゲートを検証。

## Non-goals
- 既存 `delete`（引数 1 個）の挙動変更（後方互換を維持）。
- ゴミ箱の自動期限切れ・自動掃除（`purge --older-than` は別途）。
- ゴミ箱の UI/一覧のページング・検索。
- archived との統合（別概念として並立）。
