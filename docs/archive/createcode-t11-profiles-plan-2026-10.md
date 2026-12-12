# T11 プロジェクト別設定プロファイル（ID114）計画

基準コミット: `f39e9a6`（review/createcode-current）
日付: 2026-10-12

## 目的
プロジェクト（`.createcode/config`）ごとに複数の設定プロファイル（例: `work` / `personal` / `local`）を定義し、実行時に切り替えられるようにする。現状は `base_url` / `model` / `serve.max_concurrency` の1組しか持てず、同一プロジェクトで「本番プロバイダ用」「ローカル Ollama 用」等を切り替えるにはファイルを書き換えるしかない。

## 対象機能（台帳 ID114）
- `.createcode/config` にプロファイル定義を追加:
  - `profile = <name>` … そのプロジェクトの既定プロファイル（省略可）
  - `profile.<name>.<key> = <value>` … プロファイル固有の上書き（`key` は `model` / `base_url` / `serve.max_concurrency`）
- 解決順（後勝ち）: 既定値 < トップレベルキー < 選択中プロファイルの上書き < 環境変数
- 選択方法: 明示指定（CLI `--profile NAME`）> 環境変数 `CREATECODE_PROFILE` > ファイルの `profile` キー
- CLI: `run` / `chat` / `config` に `--profile NAME` を追加。`config` は選択中プロファイル名を表示。

## 変更対象ファイル
- `internal/config/config.go`: プロファイル対応（`ResolveProfileFor` / `LoadProfileFor`、`Config.Profile` フィールド、`profile.<name>.<key>` の解決）。
- `internal/config/config_test.go`: プロファイル解決・優先順位・既定選択のテスト追加。
- `cmd/createcode/main.go`: `run` / `chat` / `config` に `--profile` を追加、`configCmd` の表示に profile を追加、`initCmd` のテンプレートにプロファイル例コメントを追記。
- `docs/archive/createcode-plan-2026-10.md`: T11 進捗追記。
- `docs/archive/createcode-trace-136.csv`: ID114 を planned→implemented。

## 手順
1. `config.go` に `Config.Profile string` を追加。
2. `resolveProfile(explicit, file)` を追加（explicit → env → file["profile"]）。
3. `ResolveProfileFor(dir, profile)` を追加し、`ResolveFor` は `ResolveProfileFor(dir, "")` に委譲（env `CREATECODE_PROFILE` を自動で拾う）。トップレベル → プロファイル上書き → env の順で解決。
4. `LoadProfileFor(dir, profile)` を追加（API キー必須チェック付き）。
5. CLI: `run` / `chat` / `config` で `--profile`（`--profile=NAME` 含む）を解析し、`LoadProfileFor` / `ResolveProfileFor` に渡す。`configCmd` は `profile: <name>`（未選択は `(default)`）を表示。
6. `initCmd` のテンプレートに `# profile = work` と `# profile.work.model = ...` の例コメントを追加。
7. テスト: 複数プロファイルの上書き、`--profile` 優先、env 優先、`profile` キー既定選択、後方互換（プロファイル無しは従来と同結果）。

## Check
- `gofmt -l .`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...`（全パッケージ緑）。
- 追加テスト: `internal/config` のプロファイルテスト。
- CLI スモーク（一時 dir）: `.createcode/config` に 2 プロファイルを書き、`createcode config`（既定）/ `createcode config --profile work` / `CREATECODE_PROFILE=personal createcode config` で model / profile 表示が切り替わることを実機確認。
- `-race` は Windows gcc 不在のため CI(Linux) 委譲。

## リスク・非対象
- 秘密情報の扱いは不変（API キーはファイルに書かない方針を維持。プロファイルでも `base_url` / `model` のみ）。
- `serve` の `--profile` フラグは今回のスコープ外（env `CREATECODE_PROFILE` は `serve` でも `config.Resolve()` 経由で自動的に効く）。
- 既存の `ResolveFor` / `LoadFor` の挙動・シグネチャは不変（後方互換）。
