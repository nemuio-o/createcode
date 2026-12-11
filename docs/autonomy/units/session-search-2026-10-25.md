# 基礎単位: セッション検索

- 作業ブランチ: `unit/search`
- Base: `origin/master` = `f181bc2`
- 対象: `internal/session`、`cmd/createcode`、`internal/apiroutes`、`docs/openapi.json`

## 実装内容

### ストレージ / FTS5

- `internal/session/store.go`
  - `Store` に起動時に一度だけ判定する `ftsSearch` を追加。
  - `migrate` の最後に FTS5 対応を判定し、`ensureMessageFTS` で索引を保証。
  - マイグレーション Step 9 `message search fts index` を追加。
- `internal/session/session_search.go`
  - `messages_fts` を `CREATE VIRTUAL TABLE IF NOT EXISTS` で作成（`tokenize='trigram'`）。
  - `messages` の INSERT / UPDATE / DELETE と `sessions` の DELETE をトリガーで同期。
  - 既存 DB は移行時に `messages` と FTS の件数を比較し、不一致なら `INSERT ... SELECT` で再構築。データ削除は行わない。
  - FTS5 非対応ビルドでは `PRAGMA compile_options` で `ENABLE_FTS5` を確認できず、索引作成を行わず `LIKE` にフォールバック。

### 検索 API

- `Store.SearchSessions(ctx, query, opts)` を追加。
  - 返却: `sessionId` / `title` / `updatedAt` / `snippet` / `role`。
  - セッション単位で最大 1 件。本文一致時は最も若い `seq` の一致メッセージ、タイトルのみ一致時は `role` 空。
  - 既定でアーカイブ済みとゴミ箱（削除）済みを除外。`All: true` で両方を含む。
  - `Limit` は既定 50、最大 200。
  - 空クエリは `SearchValidationError`。
- スニペットは一致箇所の前後 120 文字（ルーン単位）で、プレーンテキスト。`Redact` を通して秘密をマスク。
- FTS 経路はクエリが 3 ルーン以上の場合に使用。3 ルーン未満（例: 2 文字の日本語）と FTS 非対応時は `LIKE` 経路。
- `internal/session/session_search_test.go` で FTS / LIKE の両経路、日本語、複数ヒット、アーカイブ・ゴミ箱の除外と `All`、スニペット、マスク、空クエリ、limit、既存 DB 移行、更新・削除同期を検証。

### CLI

- `createcode sessions search <query> [--all] [--limit N] [--json]`
- 既存 `sessions`（引数なし）は一覧表示のまま。`cmd/createcode/main.go` の usage も更新。

### serve / OpenAPI

- `GET /api/v1/sessions/search?q=&limit=&all=` を追加。
- 非 admin の認証済み呼び出しでは temporary session の所有者フィルタを適用。
- `internal/apiroutes` と `docs/openapi.json` を同期。

## 検証

| コマンド | 結果 |
|---|---|
| `gofmt -l <変更した .go ファイル>` | 出力なし |
| `go vet ./...` | exit 0 |
| `go test ./internal/session -count=1 -timeout=1800s` | ok 24.474s |
| `go test ./cmd/createcode -count=1 -timeout=1800s` | ok 304.246s |
| `git diff --check` | 空白エラーなし |

補足: `cmd/createcode` を変更したため、指定どおり全 `cmd/createcode` テストを実行した。

## 残る制約

- 検索結果はセッション単位（1 セッション 1 件）。同一セッション内の複数メッセージヒットは返さない。
- trigram トークナイザの都合で 3 ルーン未満のクエリは FTS ではなく `LIKE` 経路になる。
- `--all` の「削除済み」はソフト削除（`trashed_sessions`）を指す。物理削除済みセッションは復元できない。
- FTS5 非対応ビルドの起動経路はコード上のフォールバックで、非対応バイナリを使った実機テストは行っていない。テストでは `ftsSearch=false` を設定して LIKE 経路を検証した。
- セッション検索にページングはなく、`limit` のみ。
- `desktop/**` は未変更。外部依存の追加なし。
