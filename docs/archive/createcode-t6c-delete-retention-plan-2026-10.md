# CreateCode — T6「データ保全と監査」実装計画（ID113 削除・保持）

作成: 2026-10-11 / リポジトリ: `C:\src\createcode`
対象ブランチ: `review/createcode-current`（基点 commit `04ea6f4` = T7 後半完了）

## 0. 背景

T6 の残り。ID113「ローカルデータのエクスポート・削除・保持設定」は export/import/backup はあるが**削除・保持（retention）が無い**。ローカル SQLite で証明できるため実装する。

## 1. 目的（T6 / ID113）

| ID | 機能 | 現状 | 本ターン |
|----|------|------|----------|
| 113 | ローカルデータのエクスポート・削除・保持設定 | partial（export/import/backup のみ） | セッション削除＋保持パージを追加 → implemented |
| 103/107/124/130 | 認証/プライバシー/復旧/storage | partial | partial 維持 |

## 2. Non-goals

- 全 DB の消去（`purge --all`）、自動スケジュール削除、serve 認証（ID103）。

## 3. 設計

- `internal/session`: `DeleteSession(ctx, id) (int64, error)`（`messages` は `ON DELETE CASCADE` で削除）、`PurgeSessionsBefore(ctx, beforeMillis) (int64, error)`（`updated_at < before` を一括削除）。
- CLI:
  - `createcode delete <sessionID>`（1 件削除、存在しなければエラー）。
  - `createcode purge --older-than DAYS --yes`（破壊的なので `--older-than` と `--yes` を必須に）。
- 既存の `export/import/backup` はそのまま。

## 4. 変更対象ファイル

- `internal/session/store.go` ＋ `store_test.go`
- `cmd/createcode/main.go`（`delete`/`purge` コマンド、usage）
- `docs/archive/createcode-trace-136.csv`（ID113）、`docs/archive/createcode-plan-2026-10.md`、本計画書

## 5. Check

- `gofmt -l .`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...`
- 追加テスト: `session.TestDeleteAndPurgeSessions`（削除＝cascade、未知 id＝0、パージ件数、パージ後 0 件）。
- 回帰: 既存 session テスト緑。

## 6. 結果（実測）

- `session.DeleteSession`（cascade）と `PurgeSessionsBefore` を追加。CLI `delete <sessionID>`・`purge --older-than DAYS --yes`（`--older-than`/`--yes` 必須）。
- Test: `session.TestDeleteAndPurgeSessions`（削除＝メッセージ cascade、未知 id=0、パージ件数、パージ後 0 件）。
- Check（実測）: `gofmt -l .` 空 / `go build ./...` 0 / `go vet ./...` 0 / `go test -count=1 ./...` FAIL なし。CLI 実機: `delete`（引数欠落→exit1）、`purge`（`--older-than` 欠落→exit1）、`purge --older-than 30`（`--yes` 欠落→exit1）。

