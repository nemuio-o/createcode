# T32 全セッション横断検索のフィルタ（ID119）実装計画

作成日: 2026-10-12
対象: CreateCode リポジトリ `C:\src\createcode`（branch `review/createcode-current`）

## 目的
ID119「全セッション横断検索・フィルタ」（P1, F5。現状 partial）を implemented にする。既存の `createcode search "<query>"`（全メッセージの LIKE 検索）に**フィルタ**を追加する: セッション ID・ロール・期間（since）・件数上限、および `--json`。ローカル（SQLite）で完全に検証可能。

## 変更対象ファイル
- `internal/session/store.go` — `SearchOptions`（SessionID/Role/Since/Limit）と `SearchFiltered(ctx, query, opts)` を追加。既存 `Search` は後方互換のラッパに。
- `internal/session/store_test.go` — `TestSearchFiltered`（session/role/since/limit の各フィルタ）。
- `cmd/createcode/main.go` — `searchCmd` に `--session` / `--role` / `--since` / `--limit` / `--json` を追加。引数解析を純関数 `parseSearchArgs(args, now)` に切り出し。help/usage 更新。
- `cmd/createcode/search_test.go`（新規）— `parseSearchArgs` の検証経路＋`searchCmd` の end-to-end（`CREATECODE_DB` を一時 DB に向け、`--session`/`--role`/`--since`/`--limit`/`--json` を stdout で検証）。
- `docs/archive/createcode-t32-search-filter-plan-2026-10.md`（本ファイル）。

## 仕様
- `createcode search "<query>" [--session ID] [--role ROLE] [--since DUR|DATE] [--limit N] [--json]`
- `--session`: 完全一致でメッセージの session_id を絞る。
- `--role`: `system|user|assistant|tool` の完全一致。
- `--since`: 期間 `Nd`/`Nh`/`Nm`/`Ns`（例 `7d`＝7日前以降）または絶対日付 `YYYY-MM-DD` / RFC3339。`created_at >= since`。
- `--limit`: 1 以上（既定 50、上限なし）。0 以下はエラー。
- `--json`: `{"session_id","seq","role","snippet"}` の配列を整形出力（ヒット 0 は `[]`）。
- 位置引数（フラグ以外）を連結してクエリにする。クエリが空なら usage エラー。未知フラグ・値欠落は usage エラー。
- LIKE のエスケープ（既存 `escapeLike`）と `snippet` を踏襲。

## 手順
1. `internal/session` に `SearchOptions`/`SearchFiltered` を追加（`Search` はラッパ）。SQL は動的 WHERE を `strings.Join(" AND ")` で構築し、値はプレースホルダ。
2. `searchCmd` を `parseSearchArgs` ＋ `SearchFiltered` に置換、help/usage 更新。
3. テスト追加（session フィルタ、cmd の parse＋end-to-end）。
4. Check: `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -timeout 120s -count=1 ./...` 全緑。
5. CLI スモーク: 一時 DB に 2 セッションを入れ、`--session`/`--role`/`--since 7d`/`--limit`/`--json` の出力を確認。
6. 独立レビュー → 台帳 ID119 partial→implemented / plan 追記 → コミット → push → CI 確認。

## Check 方法
- `go test -timeout 120s -count=1 ./...` 全緑。
- `internal/session.TestSearchFiltered` が各フィルタの絞り込みを実データで検証。
- `cmd.TestSearchCmd*` が `CREATECODE_DB` の一時 DB で `searchCmd` の出力（テキスト/JSON）を検証。

## Non-goals
- 全文検索インデックス（FTS）最適化はしない（subscript 走査のまま）。
- プロジェクト（cwd）での絞り込みは今回対象外（session/role/since/limit の 4 種）。
- `search` 以外のコマンドのフィルタ追加は対象外。
