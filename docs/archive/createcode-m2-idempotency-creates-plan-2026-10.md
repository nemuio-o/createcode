# CreateCode — M2 slice: require Idempotency-Key on resource-create POSTs

作成: 2026-10-13 / 対象: M2（冪等のアプリ規約・拡張） / ブランチ: `parallel/a`

## 1. 変更

- `cmd/createcode/serve.go`: ヘルパ `requireIdempotencyKey(w,r)` を追加し、リソース作成 POST に適用:
  - `POST /api/v1/sessions`（セッション作成）
  - `POST /api/v1/agents`（エージェント作成）
  - `POST /api/v1/projects`（プロジェクト登録）
  キー欠落は 400 problem+json。
- テスト更新: 上記への POST を一意キー付きの `postIdem` に置換。

## 2. Non-goals（後続）

- 他の変更系 POST（workflows/schedules/import/messages/git/backup/migrate/reconcile/recovery/trash 等）への
  必須化は、クライアント規約の広範変更のため段階適用。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
