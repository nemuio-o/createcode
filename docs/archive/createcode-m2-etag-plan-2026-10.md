# CreateCode — M2 (v3.1) slice: ETag / If-Match (428/412)

作成: 2026-10-13 / 対象: M2（更新の条件付き） / ブランチ: `parallel/a`

## 0. 背景

v3.1: 更新系は `If-Match`(ETag) 必須。欠落=428、不一致=412。ETag は表現全体（tokens/updated_at 含む）の
strong validator。

## 1. 変更

- `internal/session`: `UpdateSessionMeta(ctx, id, title *string, pinned, archived *bool)` を追加。
  指定フィールドを 1 文で更新し `updated_at` を必ず更新（ETag が変化する）。不在は `ErrSessionNotFound`。
- `cmd/createcode/serve.go`:
  - `GET /api/v1/sessions/{id}` → セッション＋`ETag`（`sha256(id|title|cwd|model|mode|pinned|archived|
    tokens|created|updated)` の strong validator）。不在 404。
  - `PATCH /api/v1/sessions/{id}`: `If-Match` 欠落→**428**、不一致→**412**（`*` は許可）、一致→部分更新し
    新しい `ETag` と表現を返す。`sessionETag` ヘルパ。
  - 既存 `/api/v1/session?id=` は維持。

## 2. Non-goals（後続）

- 他リソース（run/job/config 等）の ETag/If-Match。problem+json の全ハンドラ全面適用。
- `AdmitRun` の HTTP 実配線、scopes/429、レート制限。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `session.TestUpdateSessionMeta`、`cmd.TestSessionETagIfMatch`（428/412/200・ETag 変化）、
  `cmd.TestSessionItemNotFound`。
