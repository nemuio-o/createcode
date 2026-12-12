# GAP-07 プラグインマーケット / 配布

- 日付: 2026-10-25
- ブランチ: `unit/plugins`
- 基点: `1debdf8`
- 範囲: `internal/plugin` と CLI。`desktop/**` / `ui/**` / UI 文書は未変更。

## 目的

探索のみだったプラグインを、ローカルまたはリモートのカタログから導入し、有効化・無効化・削除・一覧できるようにする。マニフェストは既存の `plugin.json` を再利用し、新しい形式は作らない。

## 実装

### カタログ（`internal/plugin/market.go`）

- ローカル: `~/.createcode/plugins/catalog/<dir>/` 配下の各ディレクトリを読む。マニフェストは `plugin.json`、なければ `.claude-plugin/plugin.json`。不正なマニフェストのディレクトリは読み飛ばす。
- リモート: `CREATECODE_PLUGIN_CATALOG` の URL を JSON として取得。トップレベルは `{"plugins":[...]}` または配列。取得は HTTP(S) のみ、タイムアウト 10 秒、上限 1 MiB。`source` が相対の場合はカタログ URL を基準に解決。不正 JSON・上限超過・接続不能はエラー。
- マージ: ローカル優先。id で重複排除し id 順に並べる。
- 必須キー: `id` / `name` / `version` / `entry`。`id` は `^[a-z0-9][a-z0-9._-]*$`。`entry` は相対パスのみで、`..`・絶対パス・ドライブ名・`:`・NUL を拒否。

### 導入（`Install(id, force)`）

- カタログの `source` から `~/.createcode/plugins/<id>/` へ導入。ローカルはディレクトリまたは単一の `plugin.json`、URL は zip または単一の `plugin.json`。
- 合計 50 MiB 上限。ローカルはコピー前にサイズを確認し、zip は展開宣言サイズと実書き込み量の両方で確認。
- パス逸脱拒否: マニフェストの `entry`、カタログの `source`、zip メンバー名。zip の symlink メンバーは拒否。
- 一時ディレクトリに取得・展開してマニフェスト（id 一致・entry 実在）を検証してから rename。既存がある場合は `--force` なしでエラー、`--force` では旧ディレクトリを退避して置換し、rename 失敗時は戻す。
- id 検証はカタログ参照より先に行う（`../` などは読み込み前に拒否）。

### 状態（`Enable` / `Disable` / `Remove` / `List`）

- `~/.createcode/plugins/state.json` の `{"enabled":["id",...]}` で保持。sort + 重複排除、同一ディレクトリ内の一時ファイル + rename によるアトミック書き込み、mode 0600。
- `Enable` は導入済みマニフェストと entry を検証してから記録（冪等）。`Disable` は冪等。`Remove` はディレクトリ削除後に状態を更新。`List` は導入済みマニフェストと状態を突き合わせる。
- `CREATECODE_PLUGIN_HOME` でマーケットのルートを差し替え可能（テストと隔離導入用。既定は `~/.createcode/plugins`）。

### CLI（`cmd/createcode/plugin.go`, `cmd/createcode/main.go`）

- `createcode plugin search [query]` / `install <id> [--force]` / `enable <id>` / `disable <id>` / `remove <id>` / `list`。
- 既存の `createcode plugins`（`.createcode/plugins.json` のツール一覧）はそのまま。
- usage と環境変数一覧に `plugin` と `CREATECODE_PLUGIN_CATALOG` / `CREATECODE_PLUGIN_HOME` を追記。

## 変更ファイル

- `internal/plugin/market.go`（新規）
- `internal/plugin/market_test.go`（新規）
- `cmd/createcode/plugin.go`（新規）
- `cmd/createcode/main.go`（`plugin` ディスパッチ、usage、環境変数）

## コマンドと結果

作業ディレクトリ: `C:\src\cc-nonui\plugins`

- `gofmt -l cmd/createcode/plugin.go cmd/createcode/main.go internal/plugin/market.go internal/plugin/market_test.go` → 出力なし
- `go vet ./...` → exit 0（出力なし）
- `go test ./internal/plugin -count=1` → `ok github.com/nemuio-o/createcode/internal/plugin 14.340s`
- `go test ./cmd/createcode -count=1 -timeout=900s` → `ok github.com/nemuio-o/createcode/cmd/createcode 385.574s`
- CLI スモーク（`CREATECODE_PLUGIN_HOME` を一時ディレクトリ、ローカルカタログ 1 件）
  - `plugin search smoke` → 1 件表示（id/version/source/name）
  - `plugin install demo` → `installed demo`
  - `plugin list` → `demo  1.0.0  disabled  <home>\demo`
  - `plugin enable demo` → `enabled demo`、`plugin list` が `enabled`
  - `plugin disable demo` → `disabled demo`
  - `plugin remove demo` → `removed demo`、`plugin list` が空、`state.json` は `{"enabled": []}`
- 新規ファイルは LF / BOM なし。`main.go` は編集後に gofmt で LF 化（リポジトリは `core.autocrlf=true` のため git 上の差分は 8 行のみ）。

## テスト

`internal/plugin/market_test.go`:

- カタログ: ローカル + HTTP のマージと優先順、配列形式、相対 source 解決、不正 JSON、1 MiB 超過、source 逸脱、オフライン（接続不能）。
- 導入: ローカル成功、既存エラー、`--force` 置換、URL zip、URL 単一マニフェスト、zip の `../` 拒否、50 MiB 超過（スパースファイルで検証）、不正 id。
- 状態: enable/disable/remove の遷移、冪等性、未導入の enable 拒否、未知 id の remove 拒否、state.json の JSON 妥当性。
- マニフェスト: 必須キー、id 形式、entry の絶対パス/`..`/ドライブ名拒否。

## 未実装

- UI / HTTP API への導線（本単位では UI 編集禁止のため未接続）。
- 有効化状態は `state.json` の管理まで。既存の `DiscoverClaude` / command / hooks / trust へは接続していないため、導入・有効化だけではエージェントから実行可能にはならない（trust 付与が別途必要）。
- 配布形式はローカルディレクトリ / 単一マニフェスト / zip のみ。git URL、tar、依存解決、署名・チェックサム検証、カタログのページングやキャッシュは未対応。
- `plugin update` は未実装（再導入は `install --force`）。
- マニフェストが壊れた導入済みディレクトリは `List` で読み飛ばす（警告表示なし）。

## 次の一手

- `plugin` の HTTP API（`/api/v1/plugin-market/*`）と設定画面を追加し、search/install/enable を UI から操作可能にする（UI 単位と分離）。
- enabled なマーケット導入プラグインを `DiscoverClaude` の探索対象に加え、trust と digest 束縛を経由して commands/hooks/skills に反映する。
- `plugin update` と署名・チェックサム（`sha256`）の任意検証、カタログのスキーマ版を持たせる。
- 導入失敗時のロールバックと状態更新の順序を、実ファイル削除失敗も含めて運用テストする。
