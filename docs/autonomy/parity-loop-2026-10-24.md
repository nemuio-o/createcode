# 基礎機能パリティ ループ記録（2026-10-24）

進捗の正本。1 イテレーション = 1 機能単位。判定は「実装（コード＋対象テスト緑）」と「製品受け入れ（実 API / 実ブラウザ / 実 Wails）」を分けて記す。

- 計画: `docs/archive/createcode-feature-parity-2026-10-24.md`（Tier 0 = RV-01〜RV-12）
- ロードマップ: `docs/archive/createcode-release-roadmap-2026-10.md` RM-P1B（PB-A1〜A8 / PB-B1〜B4、ゲート G-PB）
- ブランチ: `autonomy/goal-loop-hardening-20261023`

## イテレーション 1（2026-10-24）

対象: RV-01（Web 取得ツール）、RV-10（headless JSON 出力）

### RV-01 webfetch

- 変更: `internal/tool/webfetch.go`（新規）、`internal/tool/webfetch_test.go`（新規）、`internal/tool/defaults.go`（DefaultRegistry / ReadOnlyRegistry へ登録）。
- 実装: http(s) のみ、20 秒 timeout、リダイレクト 5 回、本文上限 2MB（最大 5MB、超過は切り詰め注記）、text 系 content-type のみ、HTML→テキスト（title/script/style 除去）、承認必須。
- SSRF: 名前解決結果と接続時（Dialer.Control）の二重検査。loopback / private / link-local / unspecified / multicast / CGNAT（100.64/10）/ ベンチマーク（198.18/15）を拒否。リダイレクトは各ホップを再検査。`localhost` は常に拒否。テスト用に `AllowPrivate` と `Client` を持つ（既定は厳格）。
- 既知の限界: プロキシ環境では Dialer.Control がプロキシ接続先を検査するため、接続時検査はターゲットに効かない（事前検査とリダイレクト検査は効く）。非 UTF-8 の文字コード変換はしない。切り詰めが `<script>` 内で起きると本文が残り得る。
- 検証（2026-10-24、作業ツリー）:
  - `gofmt -l internal/tool/webfetch.go internal/tool/webfetch_test.go internal/tool/defaults.go cmd/createcode/main.go cmd/createcode/run_json_test.go` → 出力なし
  - `go vet ./...` → exit 0
  - `go test ./internal/tool -run TestWebFetch -count=1` → ok 1.285s
  - `go test ./internal/tool -count=1` → ok 12.317s
- 未実施: 実ネットワーク URL での取得、承認フロー（実 UI/CLI）での表示、製品受け入れ。

### RV-10 run --json

- 変更: `cmd/createcode/main.go`（フラグ、usage、出力分岐、失敗時の JSON）、`cmd/createcode/run_json_test.go`（新規）。
- 実装: `createcode run --json` は stdout に 1 個の JSON だけを出す（`session_id` / `run_id` / `status` / `stop_reason` / `turns` / `output`）。失敗時は `{"status":"failed","error":"..."}` を stdout に出し非 0 終了。人間向け出力は stderr へ。`run` 内の stdout 書き込みは JSON 分岐と通常分岐の 2 箇所のみであることを確認。
- 範囲: v1 は最終結果の JSON のみ。`--output-format jsonl` と JSON Schema 出力は v1.1（イベント語彙の共通化が前提）。
- 検証: `go test ./cmd/createcode -run TestRunJSON -count=1` → ok（6.585s、実装時）。`go test ./cmd/createcode -count=1 -timeout=600s` → ok 213.480s（TestRunJSON / TestRunResume 含む全パッケージ）。
- 未実施: `--json` と `--template` / `--include` / `--auto-commit` の組み合わせ、CI からの利用。

### 次

- RV-03（TODO/計画ツール）→ RV-11（外部ディレクトリ許可）→ RV-04（手動コンパクト）。
- RV-02（Web 検索）は検索プロバイダの決定（D13）待ち。RV-08/RV-09 は D12/D14 待ち。

## イテレーション 2（2026-10-24）

対象: RV-03（TODO / 計画ツール、バックエンド）

- 変更: `internal/tool/plan.go`（新規）、`internal/tool/plan_test.go`（新規）、`internal/core/registry.go`（`PlanSink` と read-only 側の登録）、`cmd/createcode/serve.go`（`plan` イベント保存と `/tools` 一覧への追加）。
- 実装: `update_plan` ツール。`steps[{step,status}]`（status は pending / in_progress / completed）、最大 50 件・各 500 文字、承認不要。`BuildRegistry` が全モードで登録し、serve は `AppendEvent(session, "plan", payload)` でスナップショットを保存。CLI 実行時は Sink が nil のためモデルへチェックリストを返すだけ。
- 検証: `gofmt -l`（対象 4 ファイル）出力なし、`go vet ./internal/tool ./internal/core ./cmd/createcode` exit 0、`go test ./internal/tool -run TestUpdatePlan` ok、`go test ./internal/tool ./internal/core` ok、`go test ./cmd/createcode -count=1` ok 157.771s。
- 未実施: UI（TodoCard/会話）での plan 表示、plan 承認ゲート（RV-05）、`events` の plan 行の剪定、`/tools` 以外の一覧（`main.go` の schedule/parallel 経路は `DefaultRegistry` 直呼びのため未登録）。
- 既知のリスク: `update_plan` の呼び出しごとに全量スナップショットを events へ追記する。頻繁な更新は行数が増える（剪定は未実装）。

## イテレーション 3（2026-10-24）

対象: RV-11（外部ディレクトリの明示許可）

- 変更: `internal/tool/workspace.go`（`ExtraRoots` / `AddRoot` / `resolveAbs` / `CREATECODE_ALLOW_DIRS`）、`internal/tool/workspace_roots_test.go`（新規）、`cmd/createcode/main.go`（`run --add-dir DIR`、usage）。
- 実装: 既定は従来どおり絶対パス拒否。`--add-dir` または環境変数で追加したディレクトリ配下のみ絶対パスを許可。検証は「存在する最深の祖先を EvalSymlinks した実パス」が Root か追加ルート内にあること。`..` は clean で除去、symlink 逸脱は拒否。`AddRoot` は存在するディレクトリのみ、canonical 化、重複拒否。環境変数に不正エントリがあれば `NewWorkspace` がエラー（fail closed）。
- 検証: `gofmt -l`（対象 3 ファイル）出力なし、`go vet ./internal/tool ./cmd/createcode` exit 0、`go test ./internal/tool -run "TestWorkspace|TestResolve|TestAddRoot|TestAllowDirs"` ok、`go test ./internal/tool -count=1` ok、`go test ./cmd/createcode -count=1` ok 193.382s。
- 未実施: UI のファイルツリー/添付から外部ディレクトリを参照する導線（`serve_fs_tree.go` は絶対パスを拒否したまま）、`deny_path` を外部ルートへ適用するかどうかの仕様化、チェックポイント（`SetBeforeWrite`）が外部書き込みを記録しない点の扱い。
- 既知のリスク: 外部ルートへの書き込みはワークスペース相対の deny glob とチェックポイントの対象外。明示許可したディレクトリという前提で受容し、UI で警告するかは未決定。

### 共通ゲート（3 イテレーション終了時点）

- `go test ./... -p 1 -count=1 -timeout=600s` → exit 0、441.6 秒、40 パッケージすべて ok（`cmd/createcode` 275.377s を含む）。
- `go vet ./...` → exit 0。
- 変更ファイルの `gofmt -l` → 出力なし。
- ブランチ HEAD は各イテレーションのコミットに分離（1 単位 = 1 コミット）。

## イテレーション 4（2026-10-24）

対象: RV-02（Web 検索ツール）

- 変更: `internal/search/search.go`（新規）、`internal/search/search_test.go`（新規）、`internal/tool/websearch.go`（新規）、`internal/tool/websearch_test.go`（新規）、`internal/tool/defaults.go`（条件付き登録）。
- 実装: `websearch` ツール。プロバイダは `CREATECODE_SEARCH_PROVIDER` で選択（`exa` / `tavily` / `brave` / `searxng`）。キーは `EXA_API_KEY` / `TAVILY_API_KEY` / `BRAVE_API_KEY`、SearXNG は `SEARXNG_URL`。**未設定ならツールを登録しない**（偽の成功を返さない）。設定不備は登録を見送る（起動は継続）。
- 仕様: 20 秒 timeout、応答 1MB 上限、limit は 1..10（既定 5）、非 2xx はプロバイダ名と status のみ、エラーにキーや応答本文を含めない。出力は `N. Title — URL` ＋スニペット300字。
- プロバイダ実装: Exa（POST JSON, `x-api-key`）、Tavily（POST JSON, body に api_key）、Brave（GET, `X-Subscription-Token`）、SearXNG（GET `format=json`、結果はクライアント側で limit に切詰め）。
- 検証: `gofmt -l`（対象 5 ファイル）出力なし、`go vet ./internal/search ./internal/tool` exit 0、`go test ./internal/search ./internal/tool -count=1` ok、`go test ./cmd/createcode -count=1` ok（下記ゲート）。
- 外部状況（2026-10-24 調査）:
  - Yahoo! JAPAN の**Web検索APIは現行のAPI一覧に存在しない**（旧 `/webapi/search/` は 404）。Yahoo!リアルタイム検索はサービスとして存続するが、提供APIは「ランキング情報（話題のポスト）」の**法人向け**のみで検索APIではない。Yahoo! JAPAN のウェブ検索は Google の結果を利用しており、スクレイピングは規約上採用しない。
  - Google CSE は新規受付終了（2027-01-01 停止）、Bing Search API は廃止。一般Web検索の現実的な選択肢は **Brave / SearXNG / Exa / Tavily / Serper**。
  - Cloudflare AI Search は Workers Free でも月 1,000 semantic + 1,000 full-text クエリの枠があるが、**自分の索引（アップロード/所有ドメイン/R2）を検索する**製品であり、一般Web検索の代替ではない。知識検索（RAG）用の別項目とする。
- 既定の推奨: **Brave を第一候補（月 $5 無料クレジット ≒ 1,000 クエリ）、SearXNG をキー不要の同梱代替**。teapot は検索ツール自体を持たず `read_url` のみ（MCP任せ）のため、この点は CreateCode が先行する。
- 多言語（追記 2026-10-24）: `CREATECODE_SEARCH_LANG` / `CREATECODE_SEARCH_COUNTRY` を追加。exa=`userLocation`（国のみ）、tavily=`country`/`language`、brave=`country`/`search_lang`、searxng=`language`（言語のみ）。未設定ならパラメータを送らない。値は検証せず各プロバイダへそのまま渡す。日本語特化は要件から外し、言語/国の指定による多言語対応を要件とする。
- 未実施: 実キーでの各プロバイダ疎通、検索結果の実 UI 表示、レート制限時の挙動。
## イテレーション 5（2026-10-24）: 外部ツール設定 1〜4

- 計画: `docs/createcode-tools-config-plan-2026-10.md`。
- 変更:
  - `internal/toolsconf/`（新規）: `~/.createcode/tools.json`（`CREATECODE_USER_CONFIG` 追従）と `<project>/.createcode/tools.json` を読み、name 単位でマージ。`${env:VAR}` 解決、`Validate`、`ResolveSecrets`、宣言的 HTTP 呼び出し（`HTTPCall`）。
  - `internal/netguard/`（新規）: URL/SSRF ガードを共有化。webfetch と HTTP ツールが同一規則（allowDomains、非公開IP拒否、リダイレクト毎ホップ、Dialer 再検査）を使う。
  - `internal/tool/httptool.go`（新規）: 宣言的 HTTP ツール。`{{param}}` 置換（URL エスケープ/JSON エスケープ）、1MB cap、100KB 出力、非2xx は status のみ、承認既定 true。
  - `internal/search/search.go`: `FromToolsConfig`（brave/tavily/exa/searxng/http、agent 別選択）。
  - `internal/core/registry.go`: `ExtraTools` / `SearchProvider`。
  - `cmd/createcode`: `tools list [--json]`、`search test <query>`、`config validate`、`run --search/--no-search`。serve も per-prompt で設定を読み、agent 名で provider を選択。
- 設計上の決定: 秘密は `${env:VAR}` のみ（DPAPI は未実装）。UI 設定編集なし。DB スキーマ変更なし（エージェント別は tools.json の `agents[name].search`）。
- 検証: toolsconf のテストはユーザーパス変更（`~/.createcode/tools.json`）に合わせて修正。その他は下記ゲート。
- 制約: 既存の `CREATECODE_SEARCH_*` は tools.json が無い場合の後方互換。`--no-search` は CLI のみ（serve は設定で制御）。
## イテレーション 6（2026-10-24）: GAP-10 キーローテーション

- 変更: `internal/provider/openai.go`（`APIKeys`、`currentKey`/`rotateKey`、`CREATECODE_API_KEYS`、`Ping`/`Chat` のリトライ）、`internal/provider/openai_test.go`。
- 仕様: 429 / 402 / 403 のみローテーション（他は即エラー）。キー数ぶんまで試行。`CREATECODE_API_KEYS` はカンマ/セミコロン/改行区切り。未設定なら従来どおり単一キー。
- 検証: `go test ./internal/provider -count=1` ok、`gofmt -l` 出力なし、`go vet ./...` exit 0、`go test ./cmd/createcode -run "TestRunResume|TestRunJSON"` ok。
- 未実施: ストリーミング経路（`ChatStream`）へのローテーション適用（本番未使用のため保留）、UI からの複数キー設定。
## イテレーション 7（2026-10-24）: RV-04 手動コンパクト（非破壊）

- 変更: `internal/session/compact.go`（新規）、`internal/session/compact_test.go`、`cmd/createcode/serve.go`（ルートと履歴選択）、`cmd/createcode/compact_test.go`。
- 仕様: `POST /api/v1/sessions/{id}/compact {focus?}`。4件未満は400、未知セッションは404。要約は provider で生成し 8000 字上限。`events` に type=`compaction`（through_seq/summary/created_at）を追記するだけで**行は削除しない**。以後のプロンプトは `HistoryAfterCompaction` で through_seq 以前を除外し、要約を system として前置。UI の履歴表示は不変。
- 検証: `go test ./internal/session ./internal/mcp` ok、`go test ./cmd/createcode -count=1` ok 248.198s、`go vet ./...` 0、gofmt クリーン。
- 未実施: UI からの実行導線、UI 上の compaction マーカー、CLI chat 経路への適用、自動コンパクションとの統合（件数ベースのまま）。
- 既知のリスク: through_seq は「要約時点の最大 seq」。以後に追加されたメッセージは通常どおり残る。要約が失敗した場合は何も書かない。

## イテレーション 8（2026-10-24）: RV-08 MCP OAuth

- 変更: `internal/mcp/oauth.go`（新規 808行）、`internal/mcp/oauth_test.go`（新規）、`internal/mcp/http.go`（Bearer 注入・401 リトライ・`ErrOAuthRequired`）。
- 仕様: OAuth 2.1 authorization code + PKCE S256 + loopback redirect + RFC 7591 DCR + refresh。discovery は protected-resource（明示URL / ルート / パス挿入）→ authorization-server（ルート/パス挿入、openid-configuration も）。トークンは `~/.createcode/mcp-tokens/` に 0600 で保存し、Windows は icacls をベストエフォート。401 は1回だけ再試行。ブラウザ自動起動はトランスポート層では行わない。
- 検証: `go test ./internal/mcp -count=1` ok、`-race` の OAuth テスト ok、`go vet ./...` 0、`go test ./cmd/createcode` ok 248.198s。
- 未実施: CLI/UI からの `Authorize` 起動導線（`ErrOAuthRequired` を受けたオペレーター向けコマンド）、`CallTool` の型付きエラー伝播、DPAPI 暗号化、クライアント登録の再利用。
- 既知のリスク: トークンは平文（0600+ACL）。リフレッシュは単一実行ロックなし。transport はサーバー名ではなく resource URL でキーイングするため、ログイン時は返却トークンをそのまま保存する必要がある。
## イテレーション 9（2026-10-24）: GAP-39 / GAP-06 / GAP-43

- GAP-39 EditorConfig: `internal/tool/editorconfig.go`（新規）＋ `fs.go` の write/edit 成功後に適用。直近の `.editorconfig` を辿り（`root=true` で停止）、`end_of_line` と `insert_final_newline` のみ反映。**新規ファイルまたは改行が混在していたファイル**だけ書き換え、既存の一貫した改行は優先。テスト7件。
- GAP-06 スキル検証: `internal/skill/validation.go`（新規）。宣言された `name` は `^[a-z0-9]+(-[a-z0-9]+)*$` かつ64字以内、`description` は宣言時に非空・1024字以内。不正な宣言は Discover でスキップ（frontmatter 無しは従来どおり）。
- GAP-43 Serper: `internal/search` に `serper`（`SERPER_API_KEY`、`gl`/`hl` は任意）を追加。`FromEnv` と `FromToolsConfig` の両対応。
- 検証: `go test ./internal/tool ./internal/skill ./internal/search` ok、`go vet ./...` 0、`go test ./cmd/createcode -count=1` ok（下記ゲート）、gofmt クリーン。
- 未実施: `.editorconfig` の `indent_style/size`（書式の再整形はしない）、DeepSeek Search&Fetch アダプタ、UI からの設定。
## イテレーション 10（2026-10-24）: RV-09 native provider / RM-P2-1 版埋込

- RV-09: `internal/provider/anthropic.go`、`gemini.go`、`factory.go`（`ForModel`）。Claude は Messages API（system 巻き上げ、tool_use/tool_result、tools→input_schema）、Gemini は generateContent（systemInstruction、functionCall/Response）。run/serve の主要経路のみ配線。エラーは status のみで本文・キーを出さない。
- RM-P2-1: `buildVersion/buildCommit/buildDate` を ldflags で注入。`version` と `version --json`、`scripts/build-release.ps1`（zip化は未）、`docs/archive/createcode-release-build-2026-10.md`。
- 検証: `go test ./internal/provider` ok、`go test ./cmd/createcode` ok 200.768s、`go vet ./...` 0、gofmt クリーン。ビルド実測: `createcode 0.0.0-test (24d5bfd) 2026-10-24T10:58:09Z`。
- 未実施: 鍵のDPAPI/安全保存、画像パート、Gemini のツール結果名が空の場合の厳密性、配布 zip/署名。

## イテレーション 11（2026-10-24）: 非同期ロードマップ（UI 除外）

対象: RV-12 画像入力、認証情報ストア + `auth`、GAP-03 hooks 拡張、GAP-15 トークン予算コンパクション、RM-P2（UI 以外）、RM-P4-2 API 失敗マトリクス。UI（`desktop/**`、`docs/createcode-ui-acceptance-2026-10.md`）は編集していない。

### 1. RV-12 画像入力（バックエンド） — `d220a08`

- `provider.Message` に `Parts []ContentPart`（text / image_url / image_base64）を追加。既存の文字列 `Content` は維持し、`MarshalJSON` は Parts がある場合だけ OpenAI 互換の配列を出し、`UnmarshalJSON` は文字列と配列の両方を受ける。
- OpenAI 互換は content 配列（base64 は data URL）、Anthropic は `image` + `source.base64`（http(s) は url source）、Gemini は `inlineData`（http(s) は `fileData`）へ変換。
- `internal/attach.LoadImages` を追加。ワークスペース外・symlink 逸脱を拒否し、png/jpeg/webp/gif のみ、1 枚 10 MiB まで。`agent.RunMessage` で Parts をそのまま provider へ渡せる。
- 未対応モデル（カタログで Vision 未設定）は OpenAI クライアントが送信前に拒否。MIME・base64・サイズも送信前に検証。
- 検証: `gofmt -l` 対象出力なし、`go vet ./...` 0、`go test ./internal/provider ./internal/attach ./internal/model ./internal/agent -count=1` ok。
- 未実施: UI からの添付導線、実プロバイダでの画像リクエスト、画像を含むセッション履歴の永続化（Parts は保存されない）。

### 2. 認証情報ストア + `createcode auth` — `1131873`

- `~/.createcode/secrets.json`（`CREATECODE_USER_CONFIG` / `CREATECODE_SECRETS` 追従）を追加。0600 で書き、Windows は `icacls /inheritance:r /grant:r <user>:F`。`CREATECODE_API_KEY` が無いとき `config.Resolve` が `api_key` を参照する。
- `auth set [NAME] VALUE` / `list` / `remove [NAME]`。値は表示せず末尾 4 文字のみ（4 文字以下は `****`）。新規行に改行を含む値・不正名は拒否。
- 検証: `go test ./internal/config ./cmd/createcode -run "TestSecret|TestAuth|TestResolve..."` ok、`go test ./internal/config -count=1` ok、Windows の icacls 継承除去テスト ok、`go vet ./...` 0。
- 未実施: DPAPI 暗号化、UI 設定画面、複数キーのローテーションとのストア連携（`CREATECODE_API_KEYS` は従来どおり環境変数のみ）。

### 3. GAP-03 hooks 拡張 — `2c2705b`

- PreToolUse / PostToolUse / PreCompact を Claude プラグインと `.createcode/hooks.json`（`pre_compact` / `pre_compact_hooks`）で受ける。stdin は `hook_event_name` と `tool_name` / `tool_input` / `tool_output` / `is_error` / `trigger`。
- PreToolUse は exit 2 で拒否、タイムアウトは拒否（fail-closed）。PostToolUse は観測のみ。PreCompact は自動コンパクションの要約前に呼び、失敗は無視する。
- 検証: `go test ./internal/hooks ./internal/agent -count=1` ok、`go test ./cmd/createcode -run TestHooks` ok、`go vet ./...` 0。
- 未実施: UI の hooks 表示更新（API は `pre_compact` を返す）、PreCompact の拒否セマンティクス（仕様上は観測のみ）。

### 4. GAP-15 トークン予算コンパクション — `0489e95`

- `model.ContextWindow` を追加（Claude/Gemini/DeepSeek/Qwen/GLM/GPT/Grok/Kimi/MiniMax/MiMo、不明は 96,000）。`Agent.SetCompactBudget(pct, window)` は既定 0.75、75 のような百分率も受け付ける。
- 件数閾値（`SetCompact`）はそのまま。トークン推定（本文 4 文字≒1、画像 1,000）が窓×75% 以上なら発火し、直近 15 メッセージを残して要約に置換。要約失敗時は履歴を変更しない。
- 検証: `go test ./internal/agent ./internal/model -count=1` ok（発火・未満・要約失敗・百分率）、`go vet ./...` 0。
- 未実施: 実 API の usage を直接使う再評価、UI への compaction マーカー、CLI からの閾値変更。

### 5. RM-P2（UI 以外） — `a6e2571`

- `scripts/build-release.ps1` が GOOS=windows/GOARCH=amd64 でビルドし、`bin/createcode-<version>-windows-amd64.zip` と `.zip.sha256` を生成。zip の SHA256・サイズも表示。
- `LICENSE`（proprietary）、`README.md`（日本語＋English summary、導入手順、既知の問題）、`CHANGELOG.md`（英語、既存コミットの要約）を追加。`docs/archive/createcode-release-build-2026-10.md` に zip 仕様を追記。
- 検証: `scripts/build-release.ps1 -Version 0.0.0-test -SkipFrontend` 実行 → zip `6284381` bytes、zip SHA256 `B5A26842...44EF3`、`createcode 0.0.0-test (0489e95) 2026-10-24T11:32:36Z`、zip 内容は `createcode.exe` のみ。zip の `.sha256` は `<hash>  <filename>` 形式。
- 未実施: Wails パッケージの zip 同梱、コード署名（証明書未決定）、インストーラ。

### 6. RM-P4-2 API 失敗マトリクス（UI 以外） — `c4c2843`

- `cmd/createcode/serve_failure_matrix_test.go` を追加。httptest + 隔離 SQLite で 400（不正 JSON）、401（トークン無し）、403（Origin 拒否）、409（冪等 in-flight）、422（冪等本文不一致）、500（temporary workspace 不成立）、502（gh 失敗）、503（同時実行上限）を実際のルートで確認。
- 5xx の body は `application/problem+json` で title/status/detail/instance を持ち、API キー・`fatal:`・生 stderr・`gh run list` を含まないことを全ケースで検証。冪等再送は同一 body と `Idempotent-Replay: true`、実行 1 回。切断は idempotency ミドルウェアで応答保存を確認。
- 検証: `go test ./cmd/createcode -run TestAPIFailureMatrix -count=1` ok、`go test ./cmd/createcode -count=1 -timeout=900s` ok 183.487s、`go vet ./...` 0、gofmt クリーン。
- 未実施: 実プロバイダ・実 GitHub・実ブラウザ/ Wails での失敗表示、全 API ルートの網羅（代表ルートのみ）。

### 共通ゲート（イテレーション 11 終了時点）

- 各単位の対象パッケージ `go test` は上記のとおり ok。`cmd/createcode` 変更単位は full package 183.487s ok。
- `go vet ./...` → 0。変更ファイルの `gofmt -l` → 出力なし。
- ブランチ `autonomy/goal-loop-hardening-20261023` に 1 単位 1 コミットで記録。UI 配下・`docs/createcode-ui-acceptance-2026-10.md` は未変更。
- 残: 実 API 画像・実キー、packaged Wails、ブラウザ、DPAPI/ACL の製品受け入れ、`go test ./... -p 1` の最終再実行（今回は対象単位ゲートまで）。

## イテレーション 11 の独立検証（2026-10-24 21:30 JST）

対象: `d220a08..c804941` の 7 コミット（自己申告のみだった範囲）。別プロセスで実行し、結果だけをここに記録する。

| コマンド | 終了コード | 結果 |
|---|---|---|
| `go vet ./...` | 0 | 指摘なし |
| `go test ./internal/... -count=1 -timeout 600s` | 0 | 41 パッケージすべて ok |
| `go test ./cmd/createcode -count=1 -timeout=900s` | 0 | ok 245.145s |
| `gofmt -l`（変更 25 ファイル） | 0 | 出力なし |
| `gofmt -l .`（リポジトリ全体） | 0 | 214 ファイルを列挙（下記の理由で既存分） |

- `gofmt -l .` の 214 件は今回の変更に起因しない。作業ツリーが `core.autocrlf=true` で既存ファイルが CRLF のため gofmt が差分とみなす（例 `internal/attach/attach.go` は 77 行すべて CRLF）。`cmd/ci` の gofmt ステップは CRLF を正規化してから比較するので、ローカル `cmd/ci` と Linux CI はどちらも影響を受けない。変更 25 ファイルは LF で、`gofmt -l` の出力は空。
- 差分レビュー所見（7 コミット）:
  - 認証情報ストア: 0600 + `icacls /inheritance:r /grant:r <user>:F`。書込直後から icacls 完了までの短い窓では継承 ACL が残る。同一マシンの別ユーザーが同時に開く必要があり実害は小さいが、厳密には「作成時に ACL を制限してから書く」方が安全。
  - hooks: PreToolUse は exit 2 とタイムアウトで拒否（fail-closed）。フック自体の起動失敗は continue のまま（Claude Code 互換の fail-open）。記録の「fail-closed」は exit 2 / タイムアウトに限られる。
  - 画像入力: `attach.LoadImages` はワークスペース外・symlink 逸脱・非画像・10 MiB 超を拒否。ただし `LoadImages` と `agent.RunMessage` は CLI / API のどちらからも呼ばれておらず、テストだけが参照している（未配線）。RV-12 は「バックエンド部品のみ」で、ユーザー導線は未提供。
  - RM-P4-2 はテスト追加のみ（実装変更なし）。5xx 本文にキー・生 stderr が混ざらないことをテストで担保。
- 判定: 7 コミットはビルド・vet・テストとも緑。RV-12 は配線が残るため完了扱いにしない。

### 独立検証で見つかったゲート不備（修正 `918f942`）

- `gofmt -l .` を CRLF 正規化して比較する `cmd/ci` の gofmt ステップが、`cmd/createcode/serve_monitor_test.go`（末尾改行なし）で赤だった。GitHub Actions の gofmt も同じ理由で赤になる状態だったため、末尾改行を追加。
- `cmd/ci` の gofmt 走査が `.gitignore` 済みの `work/` を拾い、ローカルだけ偽陽性が出ていた。走査対象から `work` を除外。
- 修正後の実測（`go run ./cmd/ci -jobs go`）: gofmt exit=0 (6.09s, 448 files) / build 0 (3.33s) / vet 0 (2.54s) / test 0 (195.65s) / test-race 0 (514.28s)、合計 721.93s、`result: passed`。作業ツリーが Astra の UI 変更で dirty のため `dirty: true`（P0-4 の clean 証拠には使わない）。
## イテレーション 13: 非UIロードマップ一括（2026-10-24 夜 〜 2026-10-25）

- 方式: async-agent（`mycommandcode2/deepseek/deepseek-v4.1-flash` のみ）で1単位=1worktree=1コミット。完了通知 → oc-remote 経由でセッション自動再開（`--notify-session`）。
- 決定: master を統合線に固定（PR積み上げは RM-P0-2 で #45–#60 をマージ済み）。UI（`desktop/**`, UI受入doc）は全単位で編集禁止。
- 統合実績（すべて CI pass・desktop 差分ゼロ）:
  - 統合1 `6618b21`: autonomy trunk + openapi / lsp / askuser / waitch / bgjobs / fmt / memory / autocont / rewind / mcpres / imgresize（12マージ）
  - 統合2 `d47d4e0`: share / ssh / i18n / knowledge / diag / wiring / gates（7マージ）
  - 統合3 `046fcdc`: sandbox(+fix) / onboard(+fix) / search43 / retention / palette / apispec / review×2（11マージ）
  - 統合4 `cadea8a`: filetree / secfix（2マージ、競合なし）
  - secfix2 `b598044`: レビュー指摘（loopback/KEY許可）の実体修正
  - 最終検証 `f14d1fc`: ビルド/リリース成果物/CI(go)/G-PB証跡
- 実装した非UI単位: GAP-01,02,05,07,08,09,11,12,16,17,18,21,22,24,25,26,27,29,30,31,32,33,34,35,37,38,40,42,43、RM-P3診断API、保守(retention)、G-PBゲート登録、配線(RV-12/子待機/ask_user/plugin)
- 独立レビュー3回（未統合ブランチ → 修正 → 追加レビュー）。重大指摘3件を修正:
  1. onboard の `api_key_env` 任意env採用＋任意送信先（O-1）
  2. retention が監査ディレクトリ内の無関係ログと稼働中ログを削除し得た（R-1/R-2）
  3. secfix の制限が実体未適用（レビュー3で検出 → secfix2 で修正）
- 既知の残:
  - UI 待ち: RV-05/06/07、GAP-18/19/20/22/23/24 のUI面
  - RM-P2 署名/installer/offline（D6 決定待ち）、RM-P4 clean CI（Astra 未コミット）、GitHub Actions（runner未割当）
  - sandbox は強制書込/読込/ネット遮断なし。notebook のセル実行なし。knowledge の外部バックエンドなし。
  - Windows の process-kill 系テストが負荷時に flaky。実時間依存の並列テストは統合2で重なり検証に変更済み。
  - G-PB は 3件のみ pass（07/08/12）。残り9件は外部/UI依存で unverified（fail-closed）。
- 運用メモ: ジョブの `read` は worktree 外を読めないため、参照資料は `%TEMP%\opencode\` にコピーして渡す。

## イテレーション 14: 基礎機能の拡張（2026-10-26）

対象: 監査 A/B/C で「報告と実装が違う」「部分実装」「未マージ」と判定された項目の統合と配線。UI（`desktop/**`）と `docs/createcode-ui-acceptance-2026-10.md` は非変更。

### 統合実績

`6618b21` → `d47d4e0` → `046fcdc` → `cadea8a` → `b598044` → `f14d1fc` → `f181bc2` → `477f6f6` → `ae6d35e` → `533258f`

- 統合6 `f181bc2`: 監査 A/B/C（`docs/autonomy/audit/audit-a-core-2026-10-25.md`、`audit-b-api-2026-10-25.md`、`audit-c-extended-2026-10-25.md`）と review3 を master へ取り込み、監査結果を台帳へ反映した。
- 統合7 `477f6f6`: 監査後に残っていた未マージ9本を統合。`unit/search` `6851eec`、`unit/cost` `a86bdd6`、`unit/logs` `91ba774`、`unit/denynorm` `44dad83`、`unit/shutdown` `f6e481d`、`unit/sanitize` `5d30275`、`unit/editanchor` `1f386c0`、`unit/mcpadd` `5f04006`、`unit/extdir` `a603cb6`。競合は検索 FTS の migration 9 と usage の v10 を両立させ、OpenAPI にセッション検索を追記して解消した。
- 統合8 `ae6d35e`: 11本を統合。`unit/cancelretry` `5748f58`、`unit/nudge` `eb4d886`、`unit/filehist` `3f2a68b`、`unit/keypool` `a56cc90`、`unit/release` `6c84daf`、`unit/planmd` `9d073f6`、`unit/model` `dcd79c0`、`unit/auditwire` `0914c0e`、`unit/mcpoauth` `9805f26`、`unit/dpapi` `82051f7`、`unit/gomodcache` `0d69b40`。`workspace.go`、provider、`mcp.go`、`secrets.go`、`fs.go` の競合を、外部ディレクトリ・キープール・DPAPI・読み取り専用キャッシュを維持する形で解消した。
- 統合9 `533258f`: `unit/plangate` `a6bdf93` を統合。migration 11 の session plans と model/plan ルートを併存させ、OpenAPI を 166 paths / 207 operations に再生成した。

ゲート実測: 統合7 `cmd/ci` passed（go 1021.38s / desktop 57.74s / frontend 70.07s / safety 55.72s）、統合8 passed（1062.91 / 55.28 / 68.60 / 53.84）、統合9 passed（1094.67 / 55.34 / 68.42 / 53.83）。各統合で `go vet ./...` exit 0、`git diff --check` 空、`desktop/**` と UI 受け入れ doc の差分なし。

### 監査 A/B/C で見つかったズレと修正

- 監査 A（コア）: GAP-07/08/11 が「実装済み」と報告されていたが HEAD には未マージで、証跡 doc も無かった。GAP-13 は「UI 待ち」ではなく backend も無く、GAP-04 は `Authorize` の本番導線が無かった。→ 監査対象の未マージ分を統合し、GAP-11 は `unit/auditwire` で run/serve/parallel の完了判定へ配線、GAP-04 は `unit/mcpoauth` で `mcp auth`（PKCE/DCR/scope 再利用）を追加、GAP-13 は `unit/plangate` で plan 承認 API/CLI と fail-closed build を追加した。
- 監査 B（API/運用）: GAP-21/26/31 が未マージ、GAP-28 の native provider 配線が一部経路のみ、`version --check` が未知フラグを無視していた。→ update/acp/notebook を統合し、`unit/model` でセッション別モデル解決を追加。`version --check` の fail-closed 化は未実施のまま残した。
- 監査 C（拡張）: GAP-35/37 の台帳先行、RV-08 の認可導線・DPAPI 欠落、RV-09 の DPAPI 欠落、RV-04 の `/compact` 欠落、RV-11 の `external_directory` 欠落、GAP-40 の古い未配線記述、G-PB の旧 HEAD pass を指摘。→ `unit/extdir` で設定 `permissions.external_directory` を追加、`unit/dpapi` で Windows の秘密ストアを DPAPI 保護、`unit/mcpoauth` で認可導線を追加、`unit/filehist`/`unit/search`/`unit/cost`/`unit/logs`/`unit/model` で不足していた基礎機能を追加した。
- 部分実装の配線: GAP-11 監査を完了判定へ、GAP-13 plan 承認を `submit_plan` → `plan approve|revise|reject` → build の fail-closed へ、MCP OAuth を `mcp auth` へ、RV-11 を設定・CLI・環境変数の3経路へ接続した。`unit/planmd` は plan モードの `plan_write` を Markdown 限定で追加し、checkpoint による undo を維持した。
- 正規化・サニタイズ: deny/allow/path の照合を大小文字・引用符・空白・`\`/`/`・先頭 `./` で正規化（`unit/denynorm`）。ツール出力は不正 UTF-8・NUL・制御文字・ANSI を `internal/textutil` で除去し、agent のメッセージと SSE 送信前に適用（`unit/sanitize`）。`unit/editanchor` は edit の複数一致を拒否し、`unit/shutdown` は serve 停止に期限を設け、`unit/cancelretry` は再試行待機をキャンセル可能にした。
- 残るズレ: GAP-35 の mention/webhook 起点実行と GAP-37 の classify モードは未実装で、台帳は引き続き「部分」と読む必要がある。RV-04 の CLI/UI `/compact`、RV-06/07 の UI、GAP-14 の UI は未着手。G-PB は `b598044` の旧証拠（07/08/12）が残るのみで、統合7〜9の HEAD では再記録していない。

### teapot / opencode の issue 由来の修正

| 出典 | 修正 | 参考にした点 | 証跡 |
|---|---|---|---|
| teapot #136 | auto-continue の文脈とハーネス表示 | 自動継続がモデルの本文と混同されないよう、由来とゴールを明示する | `auto-continue-context-2026-10-26.md` |
| teapot #152 | リトライ待機中の停止 | 停止要求が再試行待ちで無視される問題 | `retry-cancel-2026-10-26.md` |
| teapot #157 | edit の過剰一致ガード | 短いアンカーが複数箇所を黙って置換する問題 | `edit-anchor-2026-10-26.md` |
| opencode #58319 | MCP OAuth の PKCE/DCR/認可導線 | 要求 scope を落とす認可サーバーで再認証ループになる問題 | `mcp-oauth-2026-10-26.md` |
| opencode #58354 | ツール出力のサニタイズ | 不正 UTF-8・制御文字・ANSI が SQLite/JSON/端末へ流れる問題 | `tool-output-sanitize-2026-10-26.md` |
| opencode #58775 | deny パターンの正規化 | 表記差（大小文字・引用符・パス区切り）で拒否を回避できる問題 | `deny-normalization-2026-10-26.md` |
| opencode #58816 | serve 停止期限 | teardown が固まると SIGTERM を無視して停止しない問題 | `serve-shutdown-2026-10-26.md` |

いずれも issue に書かれた症状・期待挙動だけを参考にし、teapot / opencode のコードはコピーしていない。実装・テストは CreateCode の既存構造（`internal/agent`、`internal/approval`、`internal/mcp`、`internal/tool`、`internal/textutil`）に合わせて新規に書いた。
