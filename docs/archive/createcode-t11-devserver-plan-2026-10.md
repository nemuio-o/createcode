# T11 開発サーバー検出（ID53）計画

基準コミット: `c2d97fe`（review/createcode-current）
日付: 2026-10-12

## 目的
エージェントがプロジェクトの開発サーバーの起動方法を検出できるようにする。現状は「どう起動するか」が分からず、毎回ユーザーに聞くか失敗する。プロジェクトの設定ファイルから起動コマンド・パッケージマネージャ・待ち受けポートを推定し、CLI から確認できるようにする。ID54（ライブプレビュー, UI層）の土台となる検出ロジックを先に実装する。

## 対象機能（台帳 ID53）
- `internal/devserver` を新設し、`Detect(dir) (Server, bool)` を提供する。
  - `Server{ Manager, Command, Script, Port, Source }`。
- 検出規則（ローカルファイルのみ、ネットワーク不使用）:
  1. **Node**: `<dir>/package.json` の `scripts` から `dev`→`start`→`serve`→`develop` の順で最初に見つかったスクリプトを採用。パッケージマネージャは `.createcode` ロックファイル優先度 `pnpm-lock.yaml`→`pnpm`、`yarn.lock`→`yarn`、`bun.lockb`/`bun.lock`→`bun`、それ以外は `npm`。コマンドは `<manager> run <script>`。
  2. **Python/Django**: `manage.py` があれば `python manage.py runserver`（既定ポート 8000）。
  3. いずれも無ければ未検出（`false`）。
- ポート推定（Node）: スクリプト文字列内の `--port N` / `--port=N` / `-p N` / `PORT=N` を優先。無ければ `.createcode` 直下の `.env`（または `env`）の `PORT=N` を参照。いずれも無ければ 0（不明）。
- CLI: `createcode devserver [--cwd DIR] [--json]`。
  - 人間向け: `manager` / `command` / `port`（不明は `unknown`）/ `source` を表示。未検出は「no dev server detected」。
  - `--json`: 上記を1件の JSON で stdout、未検出は `{"detected": false}`。stderr に警告は出さない。
- 終了コード: 未検出でも 0（検出は情報提供）。

## 変更対象ファイル
- `internal/devserver/devserver.go`（新規）: `Server`、`Detect`、内部ヘルパ（`packageJSONScripts`、`detectManager`、`parsePort`、`envPort`）。
- `internal/devserver/devserver_test.go`（新規）: package.json の script 選択、manager 判定（pnpm/yarn/bun/npm）、ポート解析（script フラグ・.env）、Django、未検出、の各テスト。
- `cmd/createcode/main.go`: `devserver` サブコマンド追加（`devserverCmd`）、ディスパッチ `case "devserver":`、usage 行追加。
- `docs/archive/createcode-plan-2026-10.md`: T11 追記。
- `docs/archive/createcode-trace-136.csv`: ID53 を planned→implemented。

## 手順
1. `internal/devserver/devserver.go` に検出ロジックを実装（標準ライブラリのみ、`encoding/json` で package.json を解析）。
2. テストを先に書ける範囲で書き、`Detect` の各分岐を temp dir で検証。
3. `cmd/createcode/main.go` に `devserverCmd` とディスパッチ・usage を追加。
4. テスト・スモーク・台帳更新。

## Check
- `gofmt -l .`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...`（全パッケージ緑）。
- 追加テスト: `internal/devserver` の各分岐。
- CLI スモーク（一時 dir）: `package.json`+`pnpm-lock.yaml` で `pnpm run dev` とポート検出、`--json` 出力、Django、未検出、を実機確認。
- `-race` は Windows gcc 不在のため CI(Linux) 委譲。

## リスク・非対象
- ネットワーク・プロセス起動は行わない（検出のみ）。実際の起動・プレビュー（ID54）は UI/別スコープ。
- ポート既定値の推測（vite 5173 等）は誤誘導を避けるため行わない。明示指定のみ。
- `bash`/`verify` への自動注入はしない（ID133 の領分）。
