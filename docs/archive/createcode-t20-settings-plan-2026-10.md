# T20 アプリ設定・ユーザー設定管理（ID121）— 計画書

## 目的
ユーザー（アプリ）レベルの設定ファイルを追加し、プロジェクト設定とマージして解決する。CLI からその設定を表示・更新（set/unset）できるようにする。ID121「アプリ設定・ユーザー設定管理」（P0, F5）。

## 背景・現状
- 設定は env と `<dir>/.createcode/config`（プロジェクト別, key=value）のみ（`internal/config/config.go`）。
- プロジェクトをまたぐ共通設定（既定 model・base_url 等）を置く場所が無い。

## 変更対象ファイル
- `internal/config/config.go` — ユーザー設定パス・マージ読込・更新 API を追加。
- `internal/config/config_test.go` — ユーザー設定の優先順位・set/unset・BOM・既存テストのハーメティック化。
- `cmd/createcode/main.go` — `config` に `set`/`unset`/`path` サブコマンドと読み込み元表示を追加、help 追記。

## 設計
- ユーザー設定ファイル: `CREATECODE_USER_CONFIG` があればそれ、無ければ `~/.createcode/config`。
- 解決順（後のものが優先）: 既定 < ユーザー設定 < プロジェクト設定 < `profile.<name>.<key>` < 環境変数。
  - ユーザー→プロジェクトのマージはキー単位（プロジェクトが同一キーを上書き）。
- API:
  - `UserConfigPath() string` / `ProjectConfigPath(dir) string`
  - `readConfigFile` を「ユーザー→プロジェクトのマージ」に変更（内部 `readConfigFileAt(path)` を新設）
  - `SetUserConfig(key, value) error` / `UnsetUserConfig(key) error`（コメント・他キーを保持して1行だけ更新/削除。キー文字種を検証、値の改行を拒否）
- CLI:
  - `createcode config set KEY VALUE` — ユーザー設定に書き込み（`~/.createcode/` を必要なら作成）
  - `createcode config unset KEY` — ユーザー設定から削除
  - `createcode config path` — ユーザー/プロジェクトの設定パスを表示
  - `createcode config [--profile N]` — 既存の解決値表示に `user config:` / `project config:`（存在有無付き）を追加

## 手順
1. config.go にパス関数・マージ読込・更新 API を追加。
2. main.go の `configCmd` にサブコマンド分岐と表示追加、usage 追記。
3. テスト追加（優先順位・上書き・set/unset・BOM・キー検証）＋既存テストに `CREATECODE_USER_CONFIG` ガード。
4. Check → 独立レビュー → 台帳/plan 更新 → コミット/push/CI。

## Check
- `gofmt -l .`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 全緑。
- CLI スモーク（一時 HOME/`CREATECODE_USER_CONFIG`）: `config set model X`→`config` に反映、`config unset model`、`config path`、BOM 付きファイル読込、プロジェクト設定がユーザー設定に優先。
- secret をファイルに書かない。値の改行は拒否。

## Non-goals
- GUI/設定画面（UI工程待ち）。
- 設定のスキーマ厳格化・型変換（現状の key=value 文字列のまま）。
- プロジェクト設定の書き込み（`init` のスキャフォールドは既存のまま）。
- ID122 初回起動ウィザード / ID123（別項目）。

## 後続UI設計との照合 — 2026-11-05

- この計画のGUI non-goalはT20の実装範囲からの明示的な延期であり、後続UIを永久に除外する要件ではない。後続 `docs/archive/createcode-app-design-2026-10.md` §4 は「調整可能な値はSettingsモーダルへ集約」と定め、台帳ID121をS10に割り当てる。ここは要件矛盾ではなく、CLI実装後にSettings UIを仕上げる段階差として扱う。
- T20の user config ファイル、優先順位、`config set/unset/path` は実装済み。現在のSettingsDialogには9カテゴリがあり、ModelsOverviewはbase URL/model/profile/budgetなど一部の解決値を読み取り専用で表示するが、ユーザー設定ファイルを編集する画面はない。`GET /api/v1/settings` は秘密値を省いて解決済み設定を返し、`PUT /api/v1/ui/settings` はHome等のUI preference専用である。
- 2026-11-05のread-only実装: `internal/config.SettingSourceFor` が環境変数・選択profile・project・user・defaultの出所を resolver と同じ順で返す。`GET /api/v1/settings` は base URL/model/profile/budget の設定元を返し、base URL 内の資格情報/queryを共通sanitizerで伏せる。secretを含み得る`dev.command`は実値を返さず`(set)`のみ返す。ModelsOverviewは設定値の下に設定元を表示する。focused config/API tests、ModelsOverview React tests 3/3、`npm run check` がPASS。設定書込みAPI、Browser/Wails受け入れは未実施。
- ID121 の T20 設定キーを S10 に対応付けた。実装時の表示先と境界は次のとおり。

| T20 キー/設定元 | S10 の配置 | 取扱いと反映時期 |
|---|---|---|
| `base_url`, `model`, `api_key_env`, `CREATECODE_BASE_URL`, `CREATECODE_MODEL` | Models & Providers | model と endpoint は型付きフォーム候補。endpoint は資格情報を含まない host 表示と変更確認が必要。credential 値は環境変数のみで保存し、API/UIから読み戻さない。環境変数は user config より優先。次回の実行要求が設定を解決する。 |
| `budget.tokens`, `budget.steps`, `CREATECODE_BUDGET`, `CREATECODE_STEPS` | Agent loop / Budget | 0 または正の整数として検証する型付き項目候補。環境変数が優先。次回の実行要求から反映する。 |
| `serve.max_concurrency`, `CREATECODE_SERVE_MAX_CONCURRENCY` | Agent loop / Parallelism | 正の整数または既定値。サーバーの実行 semaphore は起動時に固定されるため、変更後はサーバー再起動が必要。 |
| `profile`, `profile.<name>.*`, `CREATECODE_PROFILE` | Projects / Profiles | user/project/env/profile の解決順を表示する。既存の profile 切替・管理は ID114 と重なるため、自由入力の共通 config editor には含めず専用UIで扱う。 |
| `serve.auth`, `CREATECODE_SERVE_AUTH`, `CREATECODE_SERVE_TOKEN` | Security / Privacy | token は環境変数のみ。認証変更は接続を失う可能性があり起動時の server token に依存するため、通常設定フォームから除外し、ID103 の専用フローと再接続確認で扱う。 |
| `permissions.external_directory` | Permissions | workspace 境界を広げるため ID94/96 の許可リスト・承認画面で扱い、汎用 editor からは変更しない。 |
| `dev.command`, `dev.port`, `env.*` | Environment | `dev.command` は任意コマンドを実行し、`env.*` は子プロセス環境へ渡る。secret 混入もあり得るため汎用 editor から除外し、ID51/133 の専用スキーマと説明の中で扱う。 |

- 安全な最初の編集範囲は `model`、`base_url`、`budget.tokens`、`budget.steps`、`serve.max_concurrency` の型付き項目とする。user config の任意キー書込みAPIは作らない。保存APIはサーバー側の user config だけを更新し、既存のプロジェクト設定や環境変数を上書きしない。環境変数・project/profile が勝つ場合は設定元と「保存しても現在の有効値は変わらない」状態を表示する。
- 保存は admin scope を要求し、user config file の ETag/If-Match で外部変更を検出する。資格情報は返却・監査本文・エラーへ含めない。書込実装は既存 `SetUserConfig` の単純な `os.WriteFile` をそのままHTTPへ公開せず、競合・原子的置換・再試行後の状態照会を先に設計する。`PUT /api/v1/ui/settings` は永続化先と意味が違うため流用しない。
- source 確認: `serve.go` のprompt/model-refresh経路はsession CWDの設定を要求処理ごとに解決する。一方、server auth token と max-concurrency semaphore は起動時に確定する。したがって設定ごとに「次回要求から反映」「再起動後に反映」を区別する。endpoint の最終URLや秘密値を無加工で表示しない。
- ID121はCLI機能の実装済みだけではDesktop受け入れ済みにしない。次は型付き設定表示/更新API、競合時の再読込UI、Models & Providers / Budget Settings UI、拒否・認証・反映タイミングのfocused testsを実装する。その後にbrowserとWails受け入れを行うまではPARTIALのままとする。
