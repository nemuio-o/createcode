# CreateCode — T7「Git・プロジェクト管理」実装計画（ID118 セッション一覧整理）

作成: 2026-10-11 / リポジトリ: `C:\src\createcode`
対象ブランチ: `review/createcode-current`（基点 commit `e9e1c15` = T6 完了）

## 0. 背景

ロードマップ T7。ID118「セッション一覧の整理（名前変更・ピン留め・並び替え）」は partial（`rename` はあるが**ピン留め・並び替えが無い**）。ローカル（SQLite）で証明できるため実装する。

## 1. 目的（T7 / ID118）

| ID | 機能 | 現状 | 本ターン |
|----|------|------|----------|
| 118 | セッション一覧の整理（名前変更・ピン留め・並び替え） | partial（rename のみ） | ピン留め＋ピン優先の並び替えを追加 → implemented |
| 7 | エージェント複製 | planned | planned 維持 |
| 37 | 差分へのコメント | planned | planned 維持（UI 寄り） |
| 38 | ファイル単位の承認 | planned | planned 維持 |
| 42 | Git自動コミット | planned | planned 維持（本ターン対象外） |
| 117 | プロジェクト管理 | planned | planned 維持 |

## 2. Non-goals

- Git 自動コミット（ID42）、ファイル単位承認（ID38）、差分コメント（ID37）、プロジェクト管理（ID117）。
- 外部サービス連携。

## 3. 設計

- `internal/session`: `Session.Pinned` を追加。`sessions` に `pinned INTEGER NOT NULL DEFAULT 0` を前進マイグレーションで追加（既存 DB は ALTER、冪等）。`SetPinned(ctx, id, bool)`（**updated_at は変更しない**＝ピン操作で並び替えの再帰性が暴発しない）。`ListSessions` の並びを `ORDER BY pinned DESC, updated_at DESC`。`GetSession` も `pinned` を返す。
- CLI: `createcode pin [--off] <sessionID>`。`sessions` 出力はピン済みを `*` で表示。

## 4. 変更対象ファイル

- `internal/session/store.go` ＋ `pin_test.go`
- `cmd/createcode/main.go`（`pin` コマンド、`sessions` 表示、usage）
- `docs/archive/createcode-trace-136.csv`（ID118）、`docs/archive/createcode-plan-2026-10.md`、本計画書

## 5. Check

- `gofmt -l .`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...`
- 追加テスト: `session.TestSetPinnedOrdersSessionsFirst`（既定順→ピン先頭→非ピンは新しい順→GetSession→解除で既定順復帰）。
- 回帰: 既存 session テスト緑。

## 6. 結果（実測）

- `sessions.pinned` 列（前進マイグレーション）＋`SetPinned`（updated_at 不変）＋`ListSessions` のピン優先並び替えを追加。CLI `pin [--off] <sessionID>` と `sessions` の `*` 表示。
- Test: `session.TestSetPinnedOrdersSessionsFirst`（既定順→ピン先頭→非ピン新しい順→解除で既定順復帰）。
- Check（実測）: `gofmt -l .` 空 / `go build ./...` 0 / `go vet ./...` 0 / `go test -count=1 ./...` FAIL なし。

