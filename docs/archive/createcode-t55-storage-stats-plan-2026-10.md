# CreateCode — T55「ストレージ・キャッシュ管理」実装計画

作成: 2026-10-12 / リポジトリ: `C:\src\createcode`
対象: 台帳 ID130（ストレージ・キャッシュ管理画面, F5, P1, partial）

## 0. 背景

`storage` コマンドは DB ファイルサイズ・session/message 件数のみを表示し、退避/ゴミ箱/プロジェクト/
エージェントの内訳や、回収可能な空きページ、メッセージ本文のバイト数を持たない。管理画面向けの
読み取り API が無い（ID130 partial）。

## 1. 目的

`internal/session.StorageStats` を追加し、ストレージ管理画面が必要とする読み取り専用のスナップショット
（DB サイズ・空きページ・各種件数・メッセージ本文バイト数）を 1 回で返す。

## 2. Non-goals

- `cmd/createcode/main.go` の `storage` 表示更新（integrator 所有）。
- 破壊的な圧縮（`VACUUM` 等の実行）。本 API は読み取り専用で、回収可能量を提示するだけ。
- TUI 画面そのもの（UI 工程）。

## 3. 設計（`internal/session/storage.go`）

- `type StorageStats struct { PageSize, PageCount, FreePages int; DBBytes, ReclaimBytes int64;
  Sessions, Archived, Trashed, Messages int; MessageBytes int64; Projects, Agents int }`（JSON タグ付き）。
- `(*Store).StorageStats(ctx) (*StorageStats, error)`:
  - `PRAGMA page_size` / `page_count` / `freelist_count` から `DBBytes`・`ReclaimBytes` を算出。
  - sessions / archived / trashed_sessions / messages / projects / agents の件数。
  - `MessageBytes` は `SUM(LENGTH(CAST(content AS BLOB)))`（文字数ではなくバイト数）。
- 読み取りのみ。DB を変更しない。

## 4. 変更対象ファイル

- `internal/session/storage.go`（新規）
- `internal/session/storage_test.go`（新規）
- 本計画書

## 5. Check

- `gofmt -l .`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...`
- 追加テスト: `TestStorageStats`（空 DB の整合、session/退避/ゴミ箱/プロジェクト/エージェント/本文
  バイトの反映、`DBBytes = page_size*page_count`）。
- 回帰: 既存 `session` テスト緑。
