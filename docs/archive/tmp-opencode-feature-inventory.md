# opencode ユーザー向け機能インベントリ（オフラインドキュメント由来）

調査対象: `C:\src\docs-offline\opencode\opencode.ai\docs`（英語トップレベル34フォルダ。実際に取得されていたHTMLは zh-TW レンダリング版のため、内容を日本語化して整理）
調査日: 2026-10-23 / 参照は各フォルダの `index.html`（1ページのみのフォルダはそれが全内容）

| 機能領域 | 具体的な機能 | 根拠(ファイルパス) |
|---|---|---|
| TUI | `opencode` または `opencode <path>` で起動。`@` でファイル参照（あいまい検索）、`!` でシェルコマンド実行と結果取り込み | `C:\src\docs-offline\opencode\opencode.ai\docs\tui\index.html` |
| TUI | スラッシュコマンド: /connect /compact /details /editor /exit /export /help /init /models /new /redo /sessions /share /themes /thinking /undo /unshare | `C:\src\docs-offline\opencode\opencode.ai\docs\tui\index.html` |
| TUI | エディタ設定（`/editor`・`/export` で使う外部エディタ）と TUI 表示オプション、`tui.json` によるカスタム | `C:\src\docs-offline\opencode\opencode.ai\docs\tui\index.html` |
| キーバインド | `tui.json` で leader（既定 ctrl+x）や各アクションを再割当、「none」で無効化。デスクトップ版入力・Shift+Enter 送信の設定 | `C:\src\docs-offline\opencode\opencode.ai\docs\keybinds\index.html` |
| CLI | 引数なしで TUI 起動、`opencode run "..."` で非対話実行（スクリプト用途） | `C:\src\docs-offline\opencode\opencode.ai\docs\cli\index.html` |
| CLI | セッション/起動フラグ: `--continue/-c`, `--session/-s`, `--fork`, `--prompt`, `--model/-m`, `--agent`, `--port`, `--hostname` | `C:\src\docs-offline\opencode\opencode.ai\docs\cli\index.html` |
| CLI | サブコマンド群1: `agent`(create/list), `attach`, `auth`(login/list/logout), `github`(install/run) | `C:\src\docs-offline\opencode\opencode.ai\docs\cli\index.html` |
| CLI | サブコマンド群2: `mcp`(add 等), `models`, `serve`, `session`, `stats`, `export`, `import`, `web`, `acp`, `uninstall`, `upgrade` | `C:\src\docs-offline\opencode\opencode.ai\docs\cli\index.html` |
| CLI | グローバルフラグ・環境変数、実験的機能フラグ（`OPENCODE_EXPERIMENTAL*`） | `C:\src\docs-offline\opencode\opencode.ai\docs\cli\index.html` |
| サーバー API | `opencode serve` で HTTP サーバー起動、Basic 認証、OpenAPI 仕様の公開、SSE イベントストリーム | `C:\src\docs-offline\opencode\opencode.ai\docs\server\index.html` |
| サーバー API | エンドポイント群: global / project / path&VCS / instance / config / provider / session / message / command / file / tool(実験) / LSP・formatter・MCP / agent / log / TUI / auth / event / doc | `C:\src\docs-offline\opencode\opencode.ai\docs\server\index.html` |
| SDK | `@opencode-ai/sdk` による型安全な JS/TS クライアント生成、クライアントのみモード、型・エラーハンドリング | `C:\src\docs-offline\opencode\opencode.ai\docs\sdk\index.html` |
| SDK | 構造化出力（JSON Schema 指定・出力フォーマット型）、ベストプラクティス | `C:\src\docs-offline\opencode\opencode.ai\docs\sdk\index.html` |
| エージェント | primary / subagent の2種。Task ツール経由でサブエージェントを起動 | `C:\src\docs-offline\opencode\opencode.ai\docs\agents\index.html` |
| エージェント | 内蔵エージェント: build, plan, general, explore, scout, compaction, title, summary | `C:\src\docs-offline\opencode\opencode.ai\docs\agents\index.html` |
| エージェント | 定義（JSON / Markdown）とオプション: description, temperature, max steps, disable, prompt, model, tools, permission, mode, hidden, task permission, color, top_p | `C:\src\docs-offline\opencode\opencode.ai\docs\agents\index.html` |
| カスタムコマンド | `.opencode/commands/*.md` または設定の `command` でプロンプトを登録、TUI から `/name` で実行。frontmatter に description/agent/model | `C:\src\docs-offline\opencode\opencode.ai\docs\commands\index.html` |
| カスタムコマンド | テンプレート機能: 引数 `$ARGUMENTS`、`!` によるシェル出力埋め込み、`@` ファイル参照、subtask 実行 | `C:\src\docs-offline\opencode\opencode.ai\docs\commands\index.html` |
| カスタムコマンド | 内蔵コマンド（/init, /undo, /redo, /share, /help 等）に追加する形で拡張 | `C:\src\docs-offline\opencode\opencode.ai\docs\commands\index.html` |
| カスタムツール | `.opencode/tools/` または `~/.config/opencode/tools/` に TS/JS を置き `tool()` ヘルパーで定義。args スキーマ・実行コンテキスト、複数エクスポートは `<filename>_<export>` 名、任意言語スクリプトを呼べる | `C:\src\docs-offline\opencode\opencode.ai\docs\custom-tools\index.html` |
| ツール | 内蔵ツール: bash, edit, write, read, grep, glob, lsp(実験), patch, skill, todowrite, webfetch, websearch, question | `C:\src\docs-offline\opencode\opencode.ai\docs\tools\index.html` |
| ツール | ツール単位の有効/無効・権限（allow/ask/deny）、MCP ツールへのワイルドカード指定、ignore patterns | `C:\src\docs-offline\opencode\opencode.ai\docs\tools\index.html` |
| MCP サーバー | local / remote の MCP サーバーを `mcp` 設定で追加、`enabled` で個別 ON/OFF、グローバル／エージェント別に管理 | `C:\src\docs-offline\opencode\opencode.ai\docs\mcp-servers\index.html` |
| MCP サーバー | OAuth 対応（自動認証・事前登録クライアント・認証）、組織の `.well-known/opencode` 既定値をローカル設定で上書き | `C:\src\docs-offline\opencode\opencode.ai\docs\mcp-servers\index.html` |
| プラグイン | `.opencode/plugins/`・`~/.config/opencode/plugins/` のローカルファイル、または npm パッケージ指定。npm 版は起動時に Bun で自動インストール／キャッシュ、定義されたロード順 | `C:\src\docs-offline\opencode\opencode.ai\docs\plugins\index.html` |
| プラグイン | イベントフック API（`tool.execute.before` 等）、プラグインからのカスタムツール追加、通知、.env 保護、環境変数注入、ログ、圧縮フック | `C:\src\docs-offline\opencode\opencode.ai\docs\plugins\index.html` |
| スキル | `SKILL.md` を `.opencode/skills/<name>/`・`~/.config/opencode/`・`.claude/skills/`・`.agents/skills/` に配置。git ルートまで親ディレクトリを探索して発見 | `C:\src\docs-offline\opencode\opencode.ai\docs\skills\index.html` |
| スキル | frontmatter（name/description/license/compatibility/metadata）、name の正規表現制約（1-64文字・小文字英数とハイフン）、description 1-1024文字 | `C:\src\docs-offline\opencode\opencode.ai\docs\skills\index.html` |
| スキル | `skill` 権限（allow/ask/deny）、エージェント別の権限上書き、skill ツール自体の無効化、ロード不具合の切り分け | `C:\src\docs-offline\opencode\opencode.ai\docs\skills\index.html` |
| LSP | 主要言語向け LSP サーバーを内蔵（自動インストール含む）、診断結果をエージェントへのフィードバックに利用。環境変数・初期化オプション・無効化・カスタムサーバー定義 | `C:\src\docs-offline\opencode\opencode.ai\docs\lsp\index.html` |
| フォーマッタ | ファイル書き込み・編集後に言語別フォーマッタを自動実行（biome, gofmt, cargo fmt, clang-format 等を内蔵）。無効化・カスタム定義 | `C:\src\docs-offline\opencode\opencode.ai\docs\formatters\index.html` |
| 権限 | `permission` により allow / ask / deny を判定。ツール名キーで一括設定、オブジェクト構文で入力パターン別の細粒度ルール（後勝ち） | `C:\src\docs-offline\opencode\opencode.ai\docs\permissions\index.html` |
| 権限 | ワイルドカード `*`/`?`、`~`・`$HOME` 展開、`external_directory`（作業ディレクトリ外アクセス）、`doom_loop`（同一呼び出し3回で発火）、既定値、エージェント別設定 | `C:\src\docs-offline\opencode\opencode.ai\docs\permissions\index.html` |
| ポリシー | 実験的機能 `experimental.policies`。effect(allow/deny)・action・resource の3項目、`provider.use` でプロバイダー利用可否を制御、ワイルドカードと後勝ち評価 | `C:\src\docs-offline\opencode\opencode.ai\docs\policies\index.html` |
| プロバイダー | 75+ プロバイダー対応（AI SDK / Models.dev）、`opencode auth login` で資格情報を保存、40+ の接続ガイド、カスタムプロバイダー定義 | `C:\src\docs-offline\opencode\opencode.ai\docs\providers\index.html` |
| モデル | `provider_id/model_id` 形式でのモデル指定・既定モデル設定、モデル単位オプション、バリアント（内蔵/カスタム/切替・cycle） | `C:\src\docs-offline\opencode\opencode.ai\docs\models\index.html` |
| 共有 | `/share` で会話を公開 URL（opncd.ai/s/<share-id>）化。manual（既定）/auto/disabled の3モード、`/unshare` で削除、保持期間とプライバシー注意 | `C:\src\docs-offline\opencode\opencode.ai\docs\share\index.html` |
| テーマ | 内蔵テーマ選択、ターミナル配色に追従する system テーマ、カスタムテーマの JSON 定義（色トークン）、truecolor 要件 | `C:\src\docs-offline\opencode\opencode.ai\docs\themes\index.html` |
| ルール | `AGENTS.md` によるカスタム指示（`/init` で自動生成・追記）。プロジェクト/グローバルの2階層、Claude Code 互換、優先順位、外部ファイル参照 | `C:\src\docs-offline\opencode\opencode.ai\docs\rules\index.html` |
| GitHub 連携 | Issue/PR コメントで `/opencode`・`/oc` を Mention すると GitHub Actions 上で実行。Issue トリアージ、修正＋PR 作成、GitHub App/Workflow、対応イベント、カスタムプロンプト | `C:\src\docs-offline\opencode\opencode.ai\docs\github\index.html` |
| GitLab 連携 | GitLab CI コンポーネント（`nagyv/gitlab-opencode`）でのパイプライン実行、GitLab Duo で `@opencode` を Mention し Issue 調査・MR 作成 | `C:\src\docs-offline\opencode\opencode.ai\docs\gitlab\index.html` |
| ACP | `opencode acp` で Agent Client Protocol サーバーとして起動（stdio 上の JSON-RPC）。Zed / JetBrains / Avante.nvim / CodeCompanion.nvim 対応 | `C:\src\docs-offline\opencode\opencode.ai\docs\acp\index.html` |
| IDE | VS Code / Cursor / Windsurf / VSCodium 拡張。Cmd+Esc(Ctrl+Esc) で分割ターミナル起動、選択範囲の自動共有、`@File#L37-42` のファイル参照挿入 | `C:\src\docs-offline\opencode\opencode.ai\docs\ide\index.html` |
| エンタープライズ | 集中設定の配布、SSO 連携、内部 AI ゲートウェイ限定運用、共有ページの無効化／セルフホスト、シート課金、コード・コンテキストを保存しない方針 | `C:\src\docs-offline\opencode\opencode.ai\docs\enterprise\index.html` |
| Zen | OpenCode 提供の厳選モデル一覧と専用エンドポイント。従量課金・自動チャージ・月次上限、チーム／ロール／モデルアクセス／BYOK | `C:\src\docs-offline\opencode\opencode.ai\docs\zen\index.html` |
| Go | オープンソース系コーディングモデル向け低コスト定額プラン。利用上限・推定リクエスト数・対応/非対応クライアント・エンドポイント | `C:\src\docs-offline\opencode\opencode.ai\docs\go\index.html` |
| Web | `opencode web` でブラウザ UI を起動。`--port` / `--hostname` / `--mdns` / `--mdns-domain` / `--cors`、Basic 認証、セッション管理、ターミナル接続 | `C:\src\docs-offline\opencode\opencode.ai\docs\web\index.html` |
| ネットワーク | プロキシ環境変数 `HTTPS_PROXY` / `HTTP_PROXY` / `NO_PROXY`（ローカルサーバーは必ずバイパス）、プロキシ Basic 認証、`NODE_EXTRA_CA_CERTS` によるカスタム CA 信頼 | `C:\src\docs-offline\opencode\opencode.ai\docs\network\index.html` |
| Windows/WSL | WSL 上での実行を推奨（ファイル性能・ターミナル互換）。`/mnt/c` 経由の Windows ファイルアクセス、デスクトップアプリ＋WSL サーバー、Web クライアント＋WSL 構成 | `C:\src\docs-offline\opencode\opencode.ai\docs\windows-wsl\index.html` |
| 設定 | `opencode.json(c)` の場所と優先順位（リモート／グローバル／プロジェクト／カスタムパス・カスタムディレクトリ） | `C:\src\docs-offline\opencode\opencode.ai\docs\config\index.html` |
| 設定 | スキーマ主要セクション: tui, server, tools, models, theme, agent, default_agent, share, command, keybinds, autoupdate, formatter, permission, compaction, watcher, mcp, plugin, instructions, disabled/enabled providers, experimental | `C:\src\docs-offline\opencode\opencode.ai\docs\config\index.html` |
| 設定 | 変数展開 `{env:...}` / `{file:...}` による環境変数・ファイル内容の注入 | `C:\src\docs-offline\opencode\opencode.ai\docs\config\index.html` |
| References | ローカルディレクトリや Git リポジトリをプロジェクト参照として追加、用途説明の記述、オートコンプリート非表示、フィールド設定 | `C:\src\docs-offline\opencode\opencode.ai\docs\references\index.html` |
| エコシステム | コミュニティ製プラグイン・プロジェクト・エージェントの一覧（拡張の入口） | `C:\src\docs-offline\opencode\opencode.ai\docs\ecosystem\index.html` |
