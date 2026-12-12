# T12 セッションのアーカイブ（ID115）計画

基準コミット: `7bd9b0d`（review/createcode-current）
日付: 2026-10-12

## 目的
セッションを削除せずに一覧から退避（アーカイブ）し、後から復元できるようにする。現状は一覧が全セッションを表示するか、`delete`（不可逆）しかなく「もう使わないが消したくない」を表現できない。アーカイブ済みは既定の `sessions` 一覧から隠し、専用コマンドで確認・復元する。

## 対象機能（台帳 ID115, P0）
- `sessions` テーブルに `archived INTEGER NOT NULL DEFAULT 0` を追加（既存 DB は追加型マイグレーション、`pinned` と同じ要領）。
- `session.Store`:
  - `Session.Archived bool` を追加（JSON `archived`）。
  - `SetArchived(ctx, id, archived bool) error`。
  - `ListSessions` は**アーカイブ済みを除外**（`WHERE archived=0`）。既存データは全て `archived=0` なので挙動は不変。
  - `ListArchivedSessions(ctx)` を追加（アーカイブ済みのみ、並びは `ListSessions` と同じ）。
  - `GetSession` も `archived` を読み出す。
- CLI:
  - `archive <sessionID>` … アーカイブ。`archive --off <sessionID>` で復元（`pin` と同じ流儀）。
  - `unarchive <sessionID>` … 復元（読みやすい別名）。
  - `archived` … アーカイブ済みセッションの一覧。
  - 既存 `delete`（不可逆削除）・`purge` は不変（ID116 ごみ箱は別項目として温存）。
  - usage 行・dispatch を追加。
- 終了コード: 対象が無い場合はエラー（`no such session`）。

## 変更対象ファイル
- `internal/session/store.go`: `Session.Archived`、migration、`SetArchived`、`ListArchivedSessions`、`ListSessions` の `WHERE archived=0`、`GetSession` の SELECT/Scan 更新。
- `internal/session/store_test.go`: アーカイブ→一覧から除外→`ListArchivedSessions` に出現→復元、のテスト。
- `cmd/createcode/main.go`: `archiveCmd`、`archivedCmd`、dispatch 2件、usage 2行。
- `docs/archive/createcode-plan-2026-10.md`: T12 追記。
- `docs/archive/createcode-trace-136.csv`: ID115 を planned→implemented。

## 手順
1. migration に `archived` 列を追加（ALTER ループに追記）。CREATE TABLE のカラム追加は既存テストが `IF NOT EXISTS` で通るため必須ではないが、新規 DB の一貫性のため SELECT/Scan を合わせる（`pinned` と同様に ALTER のみで担保）。
2. `Session.Archived`、SELECT 文（GetSession/ListSessions）に `archived` を追加、Scan 更新。
3. `ListSessions` に `WHERE archived=0`、`ListArchivedSessions` を追加。
4. `SetArchived` を追加。
5. CLI を追加（`archive` / `unarchive` / `archived`）。
6. テスト・スモーク・台帳更新。

## Check
- `gofmt -l .`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...`（全パッケージ緑）。
- 追加テスト: アーカイブ→除外、`ListArchivedSessions`、復元、`GetSession` の `Archived` 反映。
- CLI スモーク（一時 DB）: セッション作成→`sessions` に出る→`archive`→`sessions` から消える→`archived` に出る→`unarchive`→`sessions` に戻る、を実機確認。
- 既存 DB への `archived` 列追加が壊れないこと（一時 DB で migrate 後に既存 `delete`/`purge`/`pin` が動く）を確認。
- `-race` は Windows gcc 不在のため CI(Linux) 委譲。

## リスク・非対象
- `delete` の挙動（不可逆削除）は変更しない（ID116 ごみ箱＝削除のソフト化は別項目。設計変更になるため本ターンでは扱わない）。
- アーカイブ済みセッションの扱いは一覧からの除外のみ。`usage`/`search`/`changes` 等の横断機能からは除外しない（将来課題）。
