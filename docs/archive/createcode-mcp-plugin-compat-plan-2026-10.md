# MCP / プラグイン 外部クライアント互換対応 計画（2026-10）

## 目的

Claude Code / Claude Desktop / opencode / ChatGPT（Apps SDK）が使う MCP 設定とプラグイン定義を CreateCode Desktop がそのまま読み、既存の MCP サーバー群・プラグイン資産を持ち込めるようにする。

## 現状（コードで確認済みの事実）

- `internal/mcp/mcp.go`: stdio JSON-RPC のみ。`ServerConfig{Command,Args,Env,Disabled,Trusted}`、`Config{Servers}`、`Entry.Runnable()` は enabled かつ trusted が必須。HTTP/SSE transport・`${VAR}` 展開は無い。
- 設定は `<root>/.createcode/mcp.json` のみ（`mcp.LoadConfig`）。`~/.createcode/mcp.json` は読まない。
- `internal/plugin/plugin.go`: `<root>/.createcode/plugins.json` の `tools[]{name,description,command,args}` のみ。Claude の manifest + components 形式ではない。
- `internal/tool/mcp.go`: MCP は**単一の `mcp` ツール**（`{server,tool,arguments}`）だけで、サーバー側ツールをモデルのツール一覧へ展開しない。open code / dsh / Claude Code は各ツールを直接公開しており、ここが最大の機能差（`docs/archive/opencode-dsh-parity-gap-2026-10.md`）。
- `internal/skill/skill.go`: `.createcode/skills` と `~/.createcode/skills` の `<name>/SKILL.md` のみ。`.claude/skills`・`.agents/skills`・`.opencode/skills` と親ディレクトリ遡りは無い。
- `internal/agentdef`: `.createcode/agents` / `~/.createcode/agents` の `*.md` のみ。
- `internal/hooks`: `pre_tool` / `post_tool` のシェル文字列配列のみ。イベント名・matcher・JSON stdin は無い。
- 公開 API: `GET/PUT /api/v1/mcp`、`/api/v1/plugins`、`/api/v1/skills`、`/api/v1/agents`（`cmd/createcode/serve.go:495-513`）。frontend からこれらを呼ぶ画面は無い。

## 取り込む形式（一次情報で確認済み）

| 提供元 | ファイル | 形 |
| --- | --- | --- |
| Claude Code | `<root>/.mcp.json`、`~/.claude.json` の `mcpServers` | op: stdio `{command,args,env}` / remote `{type:"http"\|"sse"\|"ws",url,headers,headersHelper,timeout,alwaysLoad}`。`streamable-http` は `http` の別名。`url` があって `type` が無い entry は**設定エラー**（Claude はそのサーバーを skip して警告） |
| Claude Desktop | `claude_desktop_config.json` の `mcpServers` | 同上（stdio 中心） |
| Claude Code | `.mcp.json` の値 | `${VAR}` / `${VAR:-default}` 展開。資格情報系の変数は空として扱う |
| Claude Code プラグイン | `<plugin>/.claude-plugin/plugin.json`（任意）、`skills/`、`commands/`、`agents/`、`hooks/hooks.json`、`.mcp.json`、`.lsp.json`、inline `mcpServers` | manifest の未知フィールドは無視される |
| opencode | `opencode.json` / `opencode.jsonc` の `mcp` | local `{type:"local",command:[...],environment,enabled}` / remote `{type:"remote",url,headers,oauth,enabled}`、`{env:VAR}` 展開 |
| ChatGPT (Apps SDK) | ASP 側の Streamable HTTP + OAuth 2.1 | クライアント側に固有設定ファイルは無い。remote MCP を喋れればよい |

旧 ChatGPT plugins（`ai-plugin.json`）は廃止済みのため対象外。

## 設計

### 1. transport の抽象化

- `ServerConfig` に `Type`（`stdio`|`http`|`sse`）、`URL`、`Headers`、`Timeout` を追加。既存 JSON は `Command` があれば stdio として後方互換で読む。
- Streamable HTTP: `POST` + `Accept: application/json, text/event-stream`、`Mcp-Session-Id` の保存と再送、SSE レスポンスのイベント解析、`initialize` 後 `notifications/initialized`。
- Legacy SSE（`type:"sse"`): `GET` でストリーム確立 → 受信した `endpoint` に `POST`。
- `ws` と `url` のみで `type` 無しは **Claude と同じく設定エラーとして skip** し、理由を API/UI に出す（勝手に http と推測しない）。
- `Streamable-HTTP` 実装は最小（単発 request/response + 通知受信）から始め、再接続・進捗通知は後段。

### 2. 設定ソースの解決

優先度（低 → 高、同名は高優先が勝つ）:

1. `~/.createcode/mcp.json`（既存のユーザー全局）
2. `~/.claude.json` の `mcpServers`
3. `%APPDATA%\Claude\claude_desktop_config.json` の `mcpServers`
4. `<root>/.mcp.json` の `mcpServers`
5. `opencode.json` / `opencode.jsonc` の `mcp`
6. `<root>/.createcode/mcp.json`（ネイティブ・最優先）

- 全 entry を内部形へ正規化し、`Source` を保持して API/UI に表示する。
- `${VAR}` / `${VAR:-default}`（Claude）と `{env:VAR}`（opencode）を展開。未設定は空文字 + 警告。値はログ・エラーに出さない。
- `plugins.json` 形式（`tools[]`）は現状維持。

### 3. trust モデル（安全性の要）

- 外部由来（2〜5）の entry は既定で `disabled:true` / `trusted:false` として扱い、明示的に有効化するまでプロセスを起動しない。クローンしたリポジトリの `.mcp.json` による任意コマンド実行を防ぐ（Claude Code の workspace trust と同趣旨）。
- ネイティブ `.createcode/mcp.json` の既存挙動（`trusted:true` 明示で起動）は変えない。
- 有効化・信頼は `PUT /api/v1/mcp` と UI の行トグルから。CLI は非対話なので自動 trust しない。
- 信頼状態はユーザー領域（`os.UserConfigDir()/createcode/trust/<workspace hash>/mcp-trust.json`）に保存（`source` と `name` をキーにした許可リスト）。リポジトリ内の trust ファイルは読まない（同梱された trust で無承認実行されないようにするため。詳細は `createcode-p1-review-fixes-plan-2026-10.md`）。

### 4. プラグイン互換（Claude 形式）

- 探索: `<root>/.claude/plugins/**/.claude-plugin/plugin.json`、`~/.claude/plugins/**`、skills-dir の `<dir>/<name>/.claude-plugin/plugin.json`。manifest 省略時はディレクトリ名をプラグイン名にする。
- manifest 対応: `name` / `description` / `version` と components パス（`skills` / `commands` / `agents` / `hooks` / `mcpServers`）。`lspServers`・`outputStyles`・`experimental.monitors`・`dependencies`・marketplace 関連は無視して警告に出す。
- component 既定位置: `skills/<n>/SKILL.md`、`commands/*.md`、`agents/*.md`、`hooks/hooks.json`、`.mcp.json`。
- `commands/*.md` は §8 のネイティブコマンド実装（`internal/command`）を共有し、プラグイン内のコマンドは `<plugin>:<name>` で登録する。
- skills 探索はプラグイン配下に加え、`.createcode/skills`、`~/.createcode/skills`、`.claude/skills`、`.agents/skills`、`.opencode/skills`、`~/.claude/skills`、`~/.config/opencode/skills` を対象にし、git root まで親ディレクトリを遡る（open code 互換）。
- 名前空間: スキル・エージェント・コマンドは `<plugin>:<name>`。ネイティブ（`.createcode`）が同名ならネイティブ優先。
- プラグインが持つ `.mcp.json` のサーバーは §3 の trust 対象（プラグイン導入 = 信頼ではない）。
- hooks: Claude のイベントを既存 runner へ写像する。`PreToolUse` → pre_tool（matcher 一致時のみ、stdin に `{tool_name,tool_input}`、exit 2 と JSON 出力の意味論は公式リファレンスに従う）、`PostToolUse` → post_tool。`Stop` / `SessionStart` / `UserPromptSubmit` / `Notification` 等は**実行せず警告表示**（近似実行しない）。

### 5. ChatGPT 互換（remote MCP）

- クライアント側の要件は Streamable HTTP 接続のみ → §1 で充足。
- OAuth 2.1: 401 + `WWW-Authenticate` → 保護リソースメタデータ / RFC 8414 発見 → 動的クライアント登録（RFC 7591、可能な場合）→ PKCE 認可 → トークン保存 → refresh。コールバックは `127.0.0.1` のローカル HTTP。
- 認証は `oauth` 明示指定（clientId/clientSecret/scope）と自動検出の両対応、`oauth:false` で無効化。
- トークンは既存の secrets 保存方式に合わせる（平文ファイル不可）。

### 6. API / UI

- `GET /api/v1/mcp` の各 entry に `source` / `transport` / `trusted` / `enabled` / `auth`（none|oauth|oauth-authorized|error）を追加。
- 設定画面に MCP 一覧（source バッジ・transport・trust トグル・OAuth 状態・エラー理由）を追加。既存画面が無いため最小構成の一覧 + トグルに留める。
- プラグイン・スキル・エージェント API に `origin`（native|claude-plugin|claude-dir|opencode）を追加。

### 7. MCP ツールのネイティブ公開（P0・最重要）

現状は `mcp` メタツール 1 個だけで、モデルは `{server,tool,arguments}` を自分で組み立てる必要がある。open code / dsh / Claude Code と同じく、サーバーのツールを個別のツールとして公開する。

- セッション開始時（＝ツール一覧構築時）に、有効かつ trusted な全サーバーへ `initialize` → `tools/list` を実行し、`mcp__<server>__<tool>` 名でツールを登録する。サーバー名・ツール名は `[a-zA-Z0-9_-]` 以外を `_` に置換し、64 文字超は truncate + 8 桁ハッシュ。衝突したら `_2` を付ける。
- 引数スキーマはサーバーが返す `inputSchema` をそのまま使う。`description` にはサーバー名を前置する。
- 実行は既存の `mcp.Client.CallTool` を 1 呼び出し 1 プロセスで使う（現行踏襲）。将来のセッション保持は別段。
- 承認: `RequiresApproval` はサーバー設定の `approval`（`ask`|`never`、既定 `ask`）と P0-4 の許可パターンで決める。ツール単位の `allow` を設定できるようにするが、`never` を既定にはしない。
- 失敗時: サーバー単位で起動失敗しても他サーバーとネイティブツールは生かす。理由は `GET /api/v1/mcp` の `error` に出し、起動ログには secrets を出さない。
- 登録経路の統一: 現在 `tool.DefaultRegistry` は CLI（`main.go:2571`、`:4078`）、serve（`serve.go:2413`）、core（`core/registry.go:25`）の 4 箇所で個別に呼ばれる。`internal/core` に「workspace + mode + 設定から registry を組む」1 関数を置き、MCP ネイティブツール・コマンド・スキルの注入をそこで 1 回だけ行う（呼び出し側の分岐を増やさない）。
- キャッシュ: プロセス内に `{server → tools[]}` を 1 分保持し、`PUT /api/v1/mcp` と設定ファイル変更で無効化する。
- 既存 `mcp` メタツールは残す（list 用途と後方互換）。tool 名が `mcp` と衝突する場合はメタツール側を優先し、ネイティブ名は `_2` を付ける。

### 8. カスタムコマンド（P0・構造的穴）

- 新規 `internal/command`: `.createcode/commands/*.md`、`.opencode/commands/*.md`、`.claude/commands/*.md`、`~/.claude/commands/*.md`、プラグイン `commands/` を探索。
- frontmatter: `description` / `agent` / `model` / `subtask`。本文テンプレートで `$ARGUMENTS`、`!` 行のシェル出力埋め込み、`@path` のファイル内容注入。
- 実行は既存のセッション開始 API に `command` 名を渡す経路を追加（新しい実行系は作らない）。未知コマンドは 404。
- `/` パレットは frontend の composer に追加し、候補は `GET /api/v1/commands`。組み込み（`/compact` 等）は P1。
- セキュリティ: `!` のシェル実行は承認ポリシー（P0-4）を通す。プラグイン由来コマンドは trust 必須。

### 9. 権限の細粒度化（P0）

- `internal/approval/policy.go` に `allow` / `ask` / `deny` の 3 値と、ツール名 + 入力パターン（glob、後勝ち）を追加。既存のパス glob 拒否・コマンド許可/拒否はこの上に載せ替える。
- `external_directory`: workspace 外パスへの read/write を `ask` 既定にし、`allow` で緩和。現行の workspace 制限は維持。〔2026-10-23: `Workspace` の外部パス API 再設計が必要なため P0-b のスコープ外へ縮小。現行の hard deny を維持し、別計画で扱う〕
- `doom_loop`: 同一ツール + 同一入力の連続 3 回で `ask` に格上げ（拒否ではない）。
- MCP は `mcp__server__*` / `mcp__server__tool` のパターンで指定可能にする（§7 と接続）。

## 変更対象ファイル

- `internal/mcp/`: `mcp.go`（transport 分岐）、新規 `config.go`（正規化・展開・ソース解決）、`http.go`、`sse.go`、`oauth.go`、`catalog.go`（tools キャッシュ）、各 `_test.go`
- `internal/tool/mcp.go`: ネイティブツール生成（`mcp__<server>__<tool>`）と承認マッピング。`internal/tool/defaults.go` / `registry` のツール登録経路に注入
- `internal/command/`（新規）: 探索・frontmatter・テンプレート展開・実行
- `internal/plugin/`: `plugin.go`（既存維持）、新規 `claude.go`（manifest/component 探索）
- `internal/skill/skill.go`、`internal/agentdef/agentdef.go`: 探索 root の追加（origin 付き・親ディレクトリ遡り）
- `internal/hooks/`: `hooks.go`（matcher + stdin 対応）、新規 `claude.go`（イベント変換）
- `internal/approval/policy.go`: allow/ask/deny、パターン、`external_directory`、`doom_loop`
- `cmd/createcode/serve.go`: `/api/v1/mcp`・`/api/v1/plugins`・`/api/v1/skills`・`/api/v1/agents` のレスポンス拡張、`/api/v1/commands` 追加
- `desktop/frontend/src/`: MCP 設定一覧（既存の設定ページ配下に追加）、composer の `/` パレット
- `docs/`: 本書、README の設定節

## 手順

1. 設定正規化層（形式吸収・`${VAR}` 展開・source 解決）+ 単体テスト
2. MCP ツールのネイティブ公開（§7）: 偽 stdio サーバーで `mcp__<server>__<tool>` がツール一覧に出て呼べること
3. HTTP / SSE transport + `httptest` 偽サーバーでのテスト（initialize / tools/list / tools/call、セッション ID、SSE イベント分割）。HTTP サーバーのツールも §7 と同じ経路で登録されること
4. trust 既定 off + `mcp-trust.json` + API 拡張
5. 権限の細粒度化（§9）
6. カスタムコマンド（§8）+ `/` パレット
7. Claude プラグイン探索・component マッピング・名前空間
8. hooks 変換（matcher + stdin + exit code）
9. OAuth（PKCE / DCR / refresh / 保存）
10. UI（一覧 + trust トグル）、E2E、docs 更新

## Check（コマンド・実データで証明）

- `gofmt -l .` 差分なし、`go build ./...`、`go vet ./...`、`go test ./...` すべて EXIT=0
- 偽 HTTP MCP（`httptest`、Streamable HTTP と legacy SSE の両方）で `initialize` → `tools/list` → `tools/call` が通る
- 実在 stdio サーバー（`npx -y @modelcontextprotocol/server-everything`）で既存経路の回帰
- **ネイティブ公開**: 同サーバーで、モデルのツール一覧に `mcp__everything__*` が並び、`CallTool` が承認 → 実行まで通る（`go test ./internal/tool -run MCP`）
- カスタムコマンド: 一時 workspace の `.claude/commands/review.md` が `/review` として一覧に出て、`$ARGUMENTS` と `!` が展開される
- 権限: `deny` パターンでツールが実行されない、`external_directory` が既定 ask になる
- 一時 workspace に Claude `.mcp.json` / `claude_desktop_config.json` / opencode `mcp` / プラグインを置き、`GET /api/v1/mcp` が正規化済み一覧（source/transport/trust 付き）を返す
- **trust 未設定の `.mcp.json` サーバーが起動しない**こと（fail-closed の証明: プロセス一覧 or 偽サーバーへの到達 0 件）
- プラグイン: 偽 manifest + `skills/` + `agents/` + `hooks/hooks.json` で発見・`plugin:name`・matcher 一致時のみ実行
- OAuth: ローカル偽 AS で PKCE 認可 → トークン保存 → refresh 完走
- frontend `tsc --noEmit` / `npm run build` EXIT=0、ブラウザで MCP 一覧・trust トグルを実操作確認

## 非目標

- 旧 ChatGPT plugins（`ai-plugin.json`）、MCPB/DXT、ChatGPT の skills 取り込み拡張（SEP-2640、サーバー側実装）
- プラグインマーケットプレイスの install/update 管理、署名検証、LSP、output-styles、monitors
- `ws` transport（明示エラーで案内。需要があれば別計画）
- 既存 `plugins.json` の置き換え（併存させる）

## リスクと対応

- 外部設定の自動読込 = 任意コマンド実行経路 → trust 既定 off、`.createcode` 外の設定は明示許可まで起動しない。
- OAuth トークンの保管 → 既存 secrets ストアを使用、ログ・API レスポンスに出さない。
- HTTP セッション/再接続の実装量 → 単発 request/response を先に通し、再接続は別段。
- プラグイン hooks の意味論差 → 公式リファレンス準拠、未対応イベントは実行せず警告。

## 予定

- P0-a（設定正規化 + MCP ネイティブ公開 + transport + trust + API）→ P0-b（権限細粒度 + カスタムコマンド + `/` パレット）→ P1（Claude プラグイン + hooks）→ P2（OAuth + 設定 UI）。各フェーズ完了時に Check 結果を報告する。
- 差分の全体像と優先度は `docs/archive/opencode-dsh-parity-gap-2026-10.md`。本計画はそのうち MCP・スキル・コマンド・権限・プラグイン・hooks を担当する。

## 実装状況

### P0-a（2026-10-23 完了）

- transport: `internal/mcp/mcp.go` の `Session` interface に統一。`Start` が `stdio` / `http` / `sse` を分岐（`streamable-http` は `http` の別名、`url` のみはエラー）。`internal/mcp/http.go` に Streamable HTTP と legacy SSE（`Mcp-Session-Id` 捕捉、`endpoint` イベント、pending map で demux）を実装。
- 設定: `internal/mcp/config.go` の `Resolve(root)`。優先度は `~/.createcode/mcp.json` < `~/.claude.json` < `claude_desktop_config.json` < `<root>/.mcp.json` < `opencode.json(c)` < `<root>/.createcode/mcp.json`。JSONC コメント除去、`${VAR}` / `${VAR:-default}` / `{env:VAR}` 展開、`url` に `type` が無い定義は skip + 警告、`ws` は skip + 警告。読み込み結果は `Loaded{Warnings}` で返し API に出す。
- trust: 外部由来（claude-project / claude-user / claude-desktop / opencode）は定義内の `trusted:true` を無視し、ユーザー領域の `(source,name)` allowlist のみで許可。native（`.createcode/mcp.json`）は従来どおり `trusted` を使う。リポジトリ内の trust ファイルは読まない（P1-f で変更）。
- ネイティブ公開: `internal/tool/mcp.go` の `MCPNativeTool`（`mcp__<server>__<tool>`、非英数は `_`、64 文字超は truncate + 8 hex、衝突は `_2`）。`RegisterMCPTools` がサーバー単位で失敗を隔離し、1 分 TTL の `mcp.Catalog` を使う。既存メタツール `mcp` は温存。
- 登録経路: `core.BuildRegistry` に `Ctx` / `MCP` を追加し、`main.go` の 2 経路・`serve.go` の run 経路・スケジューラ・`runSubagent` から登録。**read-only（ask/plan）モードではネイティブ MCP を公開しない**（副作用不明のため保守的）。
- API: `GET /api/v1/mcp` を `Resolve` ベースに拡張（source / transport / enabled / trusted / needsTrust / envKeys / headerKeys / native。env と header の値は返さない）。`PUT /api/v1/mcp` を新設（`requireAdmin`、native は enabled/trusted 変更可、外部は trusted のみ、source 不一致は 409、`tool.RefreshMCPTools()` でキャッシュ破棄）。
- テスト: `internal/mcp/{config,trust,http}_test.go`、`internal/tool/mcp_native_test.go`、`cmd/createcode/serve_mcp_test.go`。`go build ./...` / `go vet ./...` / `go test ./...` は EXIT=0（2026-10-23）。
- 残: OAuth、UI の trust トグル、実在 stdio サーバーでの回帰確認、`gofmt` は既存ファイルが CRLF のため `gofmt -l .` が常時ノイズになる点の扱い（新規ファイルは LF で整形済み）。


### P0-b（2026-10-23 完了）

- 権限: `internal/approval/policy.go` に `Decision`（defer / allow / ask / deny）を追加。allow/deny はツール名と glob（`*?[`、例 `mcp__demo__*`）を受け付け、`ask=` キーを新設。優先順位は **deny > ask > allow > allow_cmd > base**。`tool.RequiresApproval()` は既定ヒントとして温存し、`DecisionDefer` のときだけ従来動作（既存挙動の回帰なし）。
- 適用点: `internal/agent/agent.go` の `execTool`。`DecisionDeny` は即拒否、`DecisionAllow` は承認スキップ、`DecisionAsk` は承認必須。`doom_loop` は同一 tool + 同一引数の連続 3 回目から承認必須に格上げ（明示 allow は除外）。
- カスタムコマンド: 新規 `internal/command`。探索は `~/.claude/commands` < `.opencode/commands` < `.claude/commands` < `.createcode/commands`（後勝ち、`dir:name` の名前空間）。frontmatter は `description` / `agent` / `model` / `subtask`。本文は `$ARGUMENTS` / `$1..$9` / `@path` / `!cmd` を展開。`!` は `policy.Decide("bash", ...)` が `DecisionAllow` のときだけ実行し、それ以外は **fail-closed** で展開エラー。
- API: `GET /api/v1/commands`（一覧、body は返さない）。`POST /api/v1/prompt` の body に `command` / `arguments` を追加し、`AdmitRunWithAgent` より前に展開して保存 prompt と実行 prompt を一致させる。未知コマンドは 404、展開失敗は 400。
  - 計画時の「既存のセッション開始 API に command」は誤り。`POST /api/v1/sessions` は run を作らないため、実行入口である `/api/v1/prompt` に載せた。
- UI: composer に `/` パレット（`desktop/frontend/src/features/commands/commandPalette.tsx`）。最大 8 件、↑↓ / Enter / Tab / Esc / クリック、name + description + source 表示。送信時に `/name args` を解決し `{command, arguments}` へ切り替える（未知名は通常プロンプトとして送信）。
- テスト: `internal/approval/policy_test.go`（glob・ask 優先）、`internal/agent/agent_test.go`（ask glob・doom_loop）、`internal/command/command_test.go`（探索・展開・fail-closed）、`cmd/createcode/serve_commands_test.go`（一覧・404・展開拒否）。
- Check（2026-10-23）: `go build ./...` / `go vet ./...` / `go test -count=1 ./...` EXIT=0、`npm run check` EXIT=0、`newSectionApp.test.tsx` 19 pass。
- 残: `external_directory` の ask 既定化（前述のとおり別計画）、プラグイン由来 `commands/` の trust と取り込み（P1）、`/compact` などの組み込みコマンド。
### P1-a（2026-10-23 完了）: Claude プラグイン探索 + trust + commands/skills

- 探索: 新規 `internal/plugin/claude.go`。`<root>/.claude/plugins`（深さ 3）と `~/.claude/plugins`（`CREATECODE_PLUGIN_ROOTS` で上書き可）を走査し、`.claude-plugin/plugin.json` があれば manifest、無ければディレクトリ名 + 警告。`commands` / `skills` / `agents` / `hooks` / `mcpServers` のパス上書きに対応。`lspServers` / `outputStyles` / `experimental` / `dependencies` は警告して無視。同名は先勝ち（プロジェクト優先）。
- trust: ユーザー領域 `os.UserConfigDir()/createcode/trust/<workspace hash>/plugin-trust.json`（`{"trusted":[{"dir","name"}]}`）。既定は全て未信頼。`PUT /api/v1/plugins`（admin）で切替。trust は `(正規化 dir, name)` 単位で、リポジトリ内の trust ファイルは読まない（P1-f で変更）。
- commands: `internal/command.Load` が信頼済みプラグインの `commands/*.md` を最低優先度で読み、`<plugin>:<name>` / `source: "plugin:<plugin>"` として公開。ネイティブが同名ならネイティブ優先。
- skills: `skill.DiscoverWorkspace(root)`。`.createcode` > `.claude` / `.agents` > `.opencode` を workspace から git root まで遡り、続いてユーザー root（`CREATECODE_SKILL_ROOTS` で上書き可）、最後に信頼済みプラグインの `skills/<n>/SKILL.md` を `<plugin>:<name>` で追加。`Skill` に `origin`（native|claude|opencode|plugin）と `plugin` を追加。
- API: `GET /api/v1/plugins` は従来の `items`（`plugins.json` のツール）を維持しつつ `claude`（name/description/version/dir/trusted/commands/skills/agents/warnings/hasHooks/hasMCPServers）を追加。`PUT /api/v1/plugins` は `{name,trusted}`。
- Check: `go build ./...` / `go vet ./...` / `go test -count=1 ./...` EXIT=0。
- 残（P1 の続き）: プラグイン `agents/*.md` の実行、プラグイン `.mcp.json` の MCP 解決への取り込み、`~/.claude/settings.json` の hooks、hooks のイベント写像（次項）。
### P1-b（2026-10-23 完了）: Claude プラグイン hooks の写像

- `internal/hooks` に `Entry{matcher, command, plugin, timeout}` を追加。信頼済みプラグインの `hooks/hooks.json` を `Load(root)` で読み、`PreToolUse` → `pre_tool_hooks`、`PostToolUse` → `post_tool_hooks` に写像。
- 実行: `tool.RunShellInput`（新規。`RunShell` は空 stdin で委譲）で stdin に `{"tool_name":...,"tool_input":...}` を1行渡す。`timeout` 秒（既定 60、上限 600）。
- ブロック規則: exit 2 → stderr 先頭 2,000 バイトを理由にブロック、その他の非0 → 続行、exit 0 + `{"decision":"block"}` または `hookSpecificOutput.permissionDecision == "deny"` → ブロック、`allow` → そのエントリは許可、非 JSON → 無視。legacy `.createcode/hooks.json` の意味（非0でブロック）は不変。
- 未対応イベント（Stop / SessionStart / UserPromptSubmit / Notification 等）と `type != "command"` は実行せず、`events` / `warnings` として `GET /api/v1/hooks` が返す（`pre_tool` / `post_tool` は維持）。
- 対象外として残す: `~/.claude/settings.json` の hooks（プロジェクト外の暗黙実行になるため別計画で trust 設計と併せて扱う）。
- Check: `go build ./...` / `go vet ./...` / `go test -count=1 ./...` EXIT=0。
### P1-c（2026-10-23 完了）: プラグイン `mcpServers` の取り込み

- `mcp.SourcePlugin = "plugin"` を追加。`Resolve` は信頼済みプラグインの `.mcp.json`（`mcpServers`）を**最下位**で読む（`~/.createcode/mcp.json` 以降の全ソースが上書き可能）。
- 名前は `<plugin>:<server>` に名前空間化。`normalizeClaude` を共有するため型・URL・ヘッダの検証規則は Claude 形式と同一。サーバー単位の trust は既存 `mcp-trust.json` のままで、**プラグインを信頼しても各サーバーは未信頼（needsTrust=true）から開始**（`PUT /api/v1/mcp` で許可）。
- 不正なファイルは警告のみ（起動失敗にしない）。
- Check: `go build ./...` / `go vet ./...` / `go test -count=1 ./...` EXIT=0。
### P1-d（2026-10-23 完了）: プラグイン agents

- `agentdef.ListPlugins(root)` が信頼済みプラグインの `agents/*.md` を `<plugin>:<file>` で列挙（plugin 名→ファイル名の順で決定的）。`Def` に `Description` を追加。
- `agentdef.LoadAgent(root, name)` を追加。`:` を含む名前はプラグインエージェントのみ（ファイルエージェントの `nameRe` は据え置き）。それ以外は従来の `Load`。
- `createcode` CLI の `loadAgent` / `agents` 一覧がプラグイン agents を含む。
- `POST /api/v1/prompt` は store に無いエージェント名のときだけ `agentdef.LoadAgent` にフォールバック（DB エラーではフォールバックしない）。`GET /api/v1/agents` は `items` を維持し `fileItems` / `pluginItems` を追加。
- Check: `go build ./...` / `go vet ./...` / `go test -count=1 ./...` EXIT=0。
### P1-e（2026-10-23 完了 / ブラウザ確認済）: 設定 UI

- 新規 `desktop/frontend/src/features/settings/Extensions.tsx`: MCP servers（trusted は全 source、enabled は native のみ、source 不一致の 409 で一覧再読込）、Claude plugins（trust トグル + commands/skills/agents 件数 + hooks/MCP バッジ + warnings）、Hooks（legacy・plugin フックの matcher 別集計・未対応イベント・警告）を 1 パネルに表示。`GET /api/v1/mcp|plugins|hooks` と `PUT /api/v1/mcp|plugins` のみ使用。
- `App.tsx` のカテゴリに「MCP and plugins」を追加（Agents と Models の間）。`extensionsVisited` による遅延マウント、矢印キー移動時も visited を立てる。未接続時は既存と同じ接続促し文。
- テスト `Extensions.test.tsx` 6 本を `npm test` の対象に追加。
- Check: `npm run check` EXIT=0、`npm test` 147 tests all pass（job `j-20261023032652-4cc1`）。
- ブラウザ確認（2026-10-23, job `j-20261023053709-e64d`）: `scripts/ui-e2e/settings-panel.mjs` が一時ワークスペースに demo プラグイン + `.mcp.json`(local-echo) を作り、`createcode serve` / スタブ bridge（`bridge-stub.mjs`, 127.0.0.1:9147）/ vite を起動して playwright-core（`ms-playwright/chromium-1248`）で設定パネルを実操作する。assert: MCP servers・local-echo・Untrusted・Claude plugins・demo・Hooks(Bash) の表示、`Enabled local-echo` が disabled、plugin/MCP の trust トグルが false→true→false で API と UI が一致、pageerror なし。初回実行で `Extensions` が白画面になる実バグを検出 → `handleHooks` が nil slice を JSON `null` で返し `hooks.pre_tool.length` で TypeError（error boundary 無しでツリー全体がアンマウント）していたのを `cmd/createcode/serve.go` の `emptyIfNil[T]` で常に配列を返すよう根本修正し、回帰テスト `serve_hooks_empty_test.go` を追加。
- 注: agent-browser はこの環境でブラウザ操作系コマンドが全てハングするため使用しない（経緯は AGENTS.md の作業フロー）。
### P1-f（2026-10-23 完了）: 独立レビュー指摘の修正

- 計画: `docs/archive/createcode-p1-review-fixes-plan-2026-10.md`。実装 job `j-20261023055800-145e`（32m26s）。
- F1: `handlePrompt` のカスタムコマンド展開を mode 決定・build 認可・一時 WS 検査・`requireWorkspaceSession` の後ろへ移動。`!cmd` は build モードのみ、policy allow 時のみ実行（plan は 400）。
- F2: MCP HTTP の timeout context を `call`/`notify` 側で body 読み取り後に cancel。
- F3: `catalog.Snapshot` のキャッシュ分岐を `mu` で保護。
- F4/F9: trust をユーザー領域へ移動（mcp は下記 P1-f 変更、plugin は `(dir,name)`）。リポジトリ内 trust ファイルは無視。
- F5: `GET /api/v1/mcp` は定義原本の args/url/command を返し、`${VAR}` 展開値を出さない。
- F6: enabled/trusted の書込先を source で分岐（`createcode` → project、`createcode-user` → `~/.createcode/mcp.json`）。
- F7: SSE の RPC エラーを `mcp error <code>: <message>` として返す。
- F8: `!cmd` をワークスペース root で実行（`cmd.Dir`）。
- Check: `go build ./...` / `go vet ./...` / `go test -count=1 ./...` / `go test -race ./internal/mcp ./internal/command ./internal/plugin` すべて EXIT=0（job `j-20261023055800-145e`）。`node scripts/ui-e2e/settings-panel.mjs` EXIT=0（job `j-20261023063508-4321`、trust は API 経由で付与するようハーネスを更新）。
- 独立レビュー（job `j-20261023063824-e970`）は REQUEST CHANGES: F3 の `catalog.go:57` が mu 外で `errs` を書き `concurrent map writes` でプロセスが落ちる（回帰テストも無い）。第2ラウンドで修正（`docs/archive/createcode-p1-review-fixes-plan-2026-10.md` 参照）。
- 第2ラウンド後のレビュー（job `j-20261023072254-90cc`）は REQUEST CHANGES: trust が `(source,name)` だけで定義内容に束縛されず、trust 済み repo の更新やプラグイン差し替えで承認済みコマンドが書き換わる。第3ラウンドで MCP 定義・プラグイン内容のダイジェスト束縛を追加。
- 第3ラウンド Check: `go build ./...` / `go vet ./...` / `go test -race ./internal/mcp ./internal/plugin` / `go test -count=1 ./...` すべて EXIT=0（job `j-20261023081939-c061`, `j-20261023082643-1441`）。E2E EXIT=0（job `j-20261023083535-b044`）。
- 第4ラウンド（plugin digest の hooks/scripts 束縛・MCP 定義ダイジェスト・API 409）Check: すべて EXIT=0（job `j-20261023095556-d7b1`: `go vet ./...` / `-race` mcp+plugin / `go test ./...` 41 pkg / `go build` / E2E）。独立レビュー（job `j-20261023095616-49a4`）は APPROVE（重大 0、中 1、軽 4）。
- 第5ラウンド（M-1: plugin trust 読取の警告欠如、L-1: `updateMCP` の enabled 先行永続化）は `docs/archive/createcode-p1-review-fixes-plan-2026-10.md` の第5ラウンド節で対応。Check: 段階検証 job `j-20261023102203-3d74` で `go vet ./...` EXIT=0、`go test -count=1 ./internal/plugin ./cmd/createcode` EXIT=0（208.7s）。`go test ./...` は EXIT=1 だが失敗は `TestRunMaxTurnsStops` / `TestRunAutoContinueUntilDone` の 2 件のみで、同時刻の別ワークストリームによる同一テストの `-count=20` 連打との競合による flake（同パッケージ単独実行では PASS）。独立レビュー job `j-20261023102216-a784` は APPROVE（重大 0、中 1、軽 3）。
- 第6ラウンド（テスト実効性のみ）: 中1 を `TestMCPEnabledNotPersistedWhenTrustWriteFails`（trust 破損時に 500・enabled 不変・allowlist 未記録）、軽2 を `TestDiscoverClaudeWarnsOnCorruptTrustFile` の 2 plugin 化、軽3 を `TestMCPEnabledRejectedForNonNativeRecordsNoTrust` で解消し、軽4 は受容。実装 job `j-20261023102946-90bc` EXIT=0（`gofmt -w` / `go vet ./...` / `go test -count=1 ./internal/plugin ./cmd/createcode` すべて EXIT=0）。
- 第7ラウンド（第6ラウンド レビューの重大1・中1・軽3 をテストのみで解消。製品コード変更なし）: trust ファイル探索を `os.UserConfigDir()` 基点へ、200 の対照区間＋破損後 500 の帰属、trust ファイルのバイト列検査、plugin の陽性対照、非 native 400 の detail と `mcp.Resolve(dir).Config` の不変 assert（`mcp.LoadConfig` は `.mcp.json` 由来 server を読まないため）。Check: `gofmt -l` 対象2ファイル 0 件 / `go vet ./...` EXIT=0 / `go test -count=1 ./internal/plugin` EXIT=0（10.9s）/ `go test ./cmd/createcode` PASS EXIT=0（280.4s、309 tests）。独立レビュー job `j-20261023110727-c130` は **APPROVE（重大 0、中 0、軽 2）**。軽2 件（500 の `detail` 非空 assert は 5xx の固定文言のため実効性なし／`bytes.Contains(raw, "\"s\"")` は `bytes.Equal` の方が直接）は受容し、帰属は対照区間とバイト列で担保済みとする。