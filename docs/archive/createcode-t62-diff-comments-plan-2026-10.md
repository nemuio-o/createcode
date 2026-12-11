# CreateCode — T62「差分へのコメント」実装計画

作成: 2026-10-12 / リポジトリ: `C:\src\createcode`
対象: 台帳 ID37（差分へのコメント, F6, P1, planned）

## 0. 背景

差分ビューアー（ID36）でレビューコメントを残す仕組みが無い。コメントを永続化するテーブル・API が
存在しない（ID37 planned）。

## 1. 目的

`internal/session` に差分へのコメントをセッション単位で永続化する API を追加する。ファイル・行・
side（new/old）に紐づくコメントを追加・一覧・削除できるようにする。表示・入力は integrator/UI。

## 2. Non-goals

- `cmd/createcode/main.go` の差分コメント表示・入力配線（integrator 所有）。
- コメントのスレッド・解決状態・リアクション。
- 差分の生成（`gitops` 側）。

## 3. 設計（`internal/session/comments.go` + `store.go` の schema）

- テーブル `diff_comments(id, session_id, file, line, side, author, body, created_at)`。
  `session_id REFERENCES sessions(id) ON DELETE CASCADE`（`foreign_keys=ON` によりセッション削除で連鎖削除）。
  index `(session_id, file, line, id)`。
- `type DiffComment struct { ID int64; SessionID, File string; Line int; Side, Author, Body string; CreatedAt int64 }`。
- `AddDiffComment(ctx, c) (int64, error)`: body は非空必須。side は空なら `new`、`new`/`old` 以外はエラー。
- `ListDiffComments(ctx, sessionID, file) ([]DiffComment, error)`: file 空なら全件。`file,line,id` 順。
- `DeleteDiffComment(ctx, sessionID, id) error`: 対象が無ければ `ErrMessageNotFound`。

## 4. 変更対象ファイル

- `internal/session/comments.go`（新規）
- `internal/session/comments_test.go`（新規）
- `internal/session/store.go`（schema に `diff_comments` 追加）
- 本計画書

## 5. Check

- `gofmt -l .`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...`
- 追加テスト: `TestAddListDiffComments` / `TestAddDiffCommentValidation` / `TestDeleteDiffComment` /
  `TestDiffCommentsCascadeOnSessionDelete`。
- 回帰: 既存 `session` テスト緑。
