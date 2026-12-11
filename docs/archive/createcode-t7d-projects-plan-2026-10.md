# T7d プロジェクト管理（ID117）計画

基準コミット: `87bad2c`（review/createcode-current）
日付: 2026-10-12

## 目的
ユーザーが扱ってきたプロジェクト（ワークスペース）を一覧・整理できるようにする。現状は `sessions` の `cwd` に散在するだけで、プロジェクト横断の一覧・履歴（最後に使った順）・お気に入り・明示的な追加/削除ができない。台帳 ID117（P0, MVP blocking, F4「Git・プロジェクト管理」）。

## 対象機能（ID117: 追加・履歴・お気に入り・一覧整理）
- 新テーブル `projects`（`path` 主キー, `name`, `favorite`, `created_at`, `last_used`）。
  - `CREATE TABLE IF NOT EXISTS` を既存 schema 定数に追加（`migrate` は毎 `Open` で schema を実行するため、既存 DB にも追加される。追加型で非破壊）。
- `session.Store`:
  - `Project{Path,Name,Favorite,CreatedAt,LastUsed,Sessions}`（JSON タグ）。
  - `UpsertProject(ctx, path, name)` … 存在すれば `last_used` 更新、`name` は非空指定時のみ更新、`favorite` は保持。
  - `ListProjects(ctx)` … お気に入り優先 → `last_used` 降順。`Sessions` は `sessions.cwd = path` の件数（相関サブクエリ）。
  - `GetProject(ctx, path)`、`SetProjectFavorite(ctx, path, fav)`、`DeleteProject(ctx, path)`（プロジェクト一覧からの削除のみ。セッションは削除しない）。
- 履歴の自動蓄積: `CreateSession` と `InsertSession`（import）で `cwd` が非空なら `UpsertProject(cwd, "")`。これにより `run`/`chat`/`import` したワークスペースが自動で一覧に載る（`cwd==""` は対象外）。
- CLI:
  - `projects` … 一覧（お気に入りに `*`、名前・パス・セッション数・最終使用）。
  - `projects add <path> [--name N]` … 明示追加/更新（存在しないパスの登録も許可。ファイル存在チェックはしない＝履歴の手動補完を許す）。
  - `projects rm <path>` … 一覧から削除（無ければエラー）。
  - `projects fav <path> [--off]` … お気に入り切替（無ければエラー）。
  - usage 追加、dispatch `case "projects"`。

## 変更対象ファイル
- `internal/session/store.go`: schema 定数に `projects`、`Project` 型、`UpsertProject`/`ListProjects`/`GetProject`/`SetProjectFavorite`/`DeleteProject`、`CreateSession`/`InsertSession` に upsert 追加。
- `internal/session/store_test.go`: 自動蓄積・お気に入り・削除・件数・並び順。
- `cmd/createcode/main.go`: `projectsCmd`、dispatch、usage。
- `docs/archive/createcode-plan-2026-10.md`: T7d 追記。
- `docs/archive/createcode-trace-136.csv`: ID117 を planned→implemented。

## 手順
1. schema に `projects` テーブルを追加。
2. `Project` 型と各メソッドを追加。`CreateSession`/`InsertSession` に非破壊の upsert を追加（エラーは伝播）。
3. CLI `projects` を追加。
4. テスト・スモーク・台帳更新。

## Check
- `gofmt -l .`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...`（全緑）。
- 追加テスト: `CreateSession` で `cwd` 登録→`ListProjects` に出る／件数が増える／`favorite` で並びが変わる／`DeleteProject` で消えるがセッションは残る／`cwd==""` は登録しない／upsert の name/favorite 保持。
- 既存 DB（`projects` テーブル無し）を `Open` すると自動作成されること（旧 DB での migrate）。
- CLI スモーク（一時 DB, `import` で `cwd` 付きセッション作成）: `projects` に出る→`projects fav`→先頭に→`projects add`→`projects rm`→消える、を実機確認。
- `-race` は Windows gcc 不在で CI(Linux) 委譲。

## リスク・非対象
- `CreateSession`/`InsertSession` に 2 つ目の書込みを追加するが、いずれもローカル SQLite への追加型書込み。プロジェクト upsert が失敗した場合は当該操作をエラーにする（DB 異常は元々セッション作成も失敗する）。
- `DeleteProject` はセッションを削除しない（履歴一覧からの除外のみ）。`delete`/`purge` の意味は不変。
- プロジェクト別のビルド/実行設定は ID133、パス選択 UI は UI スコープのため非対象。

## 現行実装の照合 — 2026-11-05

- この計画の初版は `CreateSession` と `InsertSession` の両方で履歴を自動登録する想定だった。現行の実装と受け入れテストでは、汎用 `CreateSession` はプロジェクトを自動登録しない（`TestCreateSessionDoesNotAutomaticallyRegisterProject`）。
- 実際の作業フォルダ付き経路は専用の `CreateProjectSession` を使い、セッション作成と project の `last_used` 更新を同一 SQLite transaction で行う。HTTP `/api/v1/sessions` は `cwd` が空なら `CreateSession`、非空なら `CreateProjectSession` を選び、CLI の run/chat と scheduled job も `CreateProjectSession` を使う。`InsertSession` は import 後に非空 cwd を `UpsertProject` する。
- したがって通常の製品作業セッションと import はプロジェクト履歴へ入る。汎用 `CreateSession` のテスト用・一時用途は一覧へ自動登録されない。初版の `CreateSession` への直接 upsert 指示は現行の専用経路に置き換わったものとして扱う。ソースに変更理由の記録は見つかっていない。
- `last_used` はプロジェクト追加/更新、project session 作成、import 時に更新される。既存プロジェクトのタブを開くだけでは更新されない。これはプロジェクト一覧 API を通した実利用では未検証であり、Home favorite/remove の確認も React DOM テストまで。Browser/packaged Wails acceptance は別途必要。
