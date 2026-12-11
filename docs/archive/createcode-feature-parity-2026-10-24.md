# CreateCode 機能パリティ調査（2026-10-24）

目的: Claude Code / Codex / opencode / DeepSeek Harness（dsh）と CreateCode を、**基礎機能**の観点で同一表に並べ、欠落を実装計画へ落とす。
検証対象: `C:\src\createcode-autonomy` HEAD `f659ef4`（2026-10-24）。CreateCode 列はコードで確認した事実のみ。他製品列は公式ドキュメント（Claude Code はオフライン文書、Codex は公式サイト、opencode はオフライン文書）と既存インベントリに基づく。

- 既存資料: `docs/archive/tmp-opencode-feature-inventory.md`（opencode 54 行）、`docs/archive/tmp-dsh-feature-inventory.md`（dsh 97 行）、`docs/archive/opencode-dsh-parity-gap-2026-10.md`（2026-10 時点の差分。本調査で現行 HEAD に合わせて更新）
- 本書は「機能の有無」の調査であり、商品受け入れ（実機・実ブラウザ）の証拠ではない。受け入れは `docs/archive/createcode-release-readiness-plan-2026-10.md` のゲートで判定する。

## 1. 凡例

`●` 実装あり（製品機能として利用可能） / `◐` 部分実装 / `○` 無し（コード探索済み） / `−` その製品に概念が無い / `?` 公式資料で確認できず

## 1.1 2026-10-25/26 非UI一括実装の結果（下表の状態より優先）

下表の `○`/`◐` は 2026-10-24 時点の調査結果であり、以下は 2026-10-25〜26 に master へ統合済みの実装。
証跡は単位ごとの `docs/autonomy/units/*.md`。master: `533258f`（統合1 `6618b21` → 統合2 `d47d4e0` → 統合3 `046fcdc` → 統合4 `cadea8a` → secfix2 `b598044` → 最終検証 `f14d1fc` → 統合6 `f181bc2` → 統合7 `477f6f6` → 統合8 `ae6d35e` → 統合9 `533258f`）。
統合7〜9の `go run ./cmd/ci` は pass（統合7: go 1021.38s / desktop 57.74s / frontend 70.07s / safety 55.72s、統合8: 1062.91 / 55.28 / 68.60 / 53.84、統合9: 1094.67 / 55.34 / 68.42 / 53.83）。`go vet ./...` と `git diff --check` は各統合で問題なし。

| 単位 | 内容 | 証跡 |
|---|---|---|
| GAP-01 | LSP（定義/参照/診断、gopls 未導入時は明示 unavailable） | `gap-01-lsp-2026-10-24.md` |
| GAP-02 | 書込後の自動整形（Go/JSON/prettier 検出時） | `gap-02-autofmt-2026-10-24.md` |
| GAP-05 | MCP resources / prompts 公開 | `gap-05-mcp-resources-2026-10-24.md` |
| GAP-07 | プラグイン導入/有効化/削除（ローカル/HTTP カタログ） | `gap-07-plugin-market-2026-10-24.md` |
| GAP-08 | サブエージェント personas / reference・fork | `gap-08-personas-2026-10-24.md` |
| GAP-09 | 子待機 `wait_children`（イベント駆動） | `gap-09-wait-children-2026-10-24.md` |
| GAP-11 | ゴール完了の独立監査（fail-closed） | `gap-11-goal-audit-2026-10-24.md` |
| GAP-12 | 自動継続ナッジ（`--auto-continue`） | `gap-12-auto-continue-2026-10-24.md` |
| GAP-16 | メモリ階層 / import / decisions・feedback | `gap-16-memory-2026-10-24.md` |
| GAP-17 | メッセージ単位 rewind | `gap-17-rewind-2026-10-24.md` |
| GAP-18 | ファイルツリー API ＋ インライン編集 409（UI は Astra） | `gap-18-files-api-2026-10-25.md` |
| GAP-21 | 更新チェック / 版表示 | `gap-21-update-check-2026-10-24.md` |
| GAP-22 | onboarding CLI（`createcode init`） | `gap-22-onboarding-2026-10-24.md` |
| GAP-24 | キーマップ永続化 + コマンドカタログ API（UI は Astra） | `gap-24-keymap-2026-10-24.md` |
| GAP-25 | i18n（en/ja、`--lang`） | `gap-25-i18n-2026-10-24.md` |
| GAP-26 | ACP 相当 app-server（stdio JSON-RPC） | `gap-26-acp-2026-10-24.md` |
| GAP-27 | OpenAPI 3.1 生成 + ルート同期テスト | `gap-27-openapi-2026-10-24.md`, `api-schema-2026-10-24.md` |
| GAP-29 | 画像入力の実配線（RV-12 完了） | `wiring-2026-10-24.md` |
| GAP-30 | バックグラウンドジョブツール | `gap-30-background-jobs-2026-10-24.md` |
| GAP-31 | Notebook（nbformat 4）編集。セル実行は未対応 | `gap-31-notebook-2026-10-24.md` |
| GAP-32 | SSH リモート実行（別名限定） | `gap-32-ssh-2026-10-24.md` |
| GAP-33 | 共有リンク（期限・失効・マスク） | `gap-33-share-links-2026-10-24.md` |
| GAP-34 | OS サンドボックス（Job Object 隔離、強制書込/ネット遮断は未対応） | `gap-34-sandbox-2026-10-24.md`, `sandbox-review-fix-2026-10-25.md` |
| GAP-35 | GitHub mention / PR 起点ワークフロー | `gap-35-github-flow-2026-10-24.md` |
| GAP-37 | 承認モード（ask/classify/bypass） | `gap-37-approval-modes-2026-10-24.md` |
| GAP-38 | `ask_user` ツール | `gap-38-ask-user-2026-10-24.md` |
| GAP-40 | 添付画像のリサイズ | `gap-40-image-resize-2026-10-24.md` |
| GAP-42 | 知識検索（ローカル BM25、外部バックエンドは未実装） | `gap-42-knowledge-2026-10-24.md` |
| GAP-43 | DeepSeek 検索アダプタ（公式 Search API） | `gap-43-search-2026-10-24.md` |
| セッション検索 | FTS5（trigram）+ LIKE フォールバック、CLI `sessions search`、`GET /sessions/search` | `session-search-2026-10-25.md` |
| 使用量/コスト | 期間・セッション別の使用量、`pricing.json` による推定コスト、CLI `usage`、`GET /usage` | `usage-cost-2026-10-25.md` |
| ログ閲覧 | run/tool intent/job/承認監査の統合、`--since`/`--tail`/`--json`/`--follow`、`GET /logs` | `logs-2026-10-25.md` |
| セッション別モデル | 設定 < agent < session < `--model` < env の解決、CLI `model`、`GET/PUT /sessions/{id}/model` | `session-model-2026-10-26.md` |
| ファイル履歴 | checkpoint を使ったパス別履歴・差分・復元、CLI `history`、`GET /files/history` | `file-history-2026-10-25.md` |
| RV-11 外部パス許可 | `permissions.external_directory` + `--add-dir` + `CREATECODE_ALLOW_DIRS`、glob/symlink 逸脱の拒否 | `extdir-2026-10-25.md` |
| MCP add/remove | `createcode mcp add/remove`。project/user の `.createcode/mcp.json` を原子的に更新 | `mcp-add-2026-10-26.md` |
| 拒否正規化 | deny/allow/path を大小文字・引用符・空白・`\`/`/`・先頭 `./` で正規化 | `deny-normalization-2026-10-26.md` |
| ツール出力サニタイズ | 不正 UTF-8・NUL・制御文字・ANSI を除去、1 MiB 上限、agent と SSE に適用 | `tool-output-sanitize-2026-10-26.md` |
| serve 停止期限 | SIGINT/SIGTERM、既定 15 秒（1〜120 秒）、期限超過時は `Close` で強制切断 | `serve-shutdown-2026-10-26.md` |
| edit 過剰一致ガード | 複数一致は拒否、`all:true` で全置換、8 rune 未満は `force:true`、`line` で範囲限定 | `edit-anchor-2026-10-26.md` |
| リトライ中断 | 再試行待機を context 対応、429 を `ErrRateLimited` としてタグ付け、stream の cancel を反映 | `retry-cancel-2026-10-26.md` |
| auto-continue 文脈 | `[harness]` 前置、ゴール（500 rune 上限）、連続ナッジの差分行 | `auto-continue-context-2026-10-26.md` |
| API キープール | `provider#N` 形式の複数キー、401/403/429/402 でローテーション、`keys.log` 監査 | `key-pool-2026-10-26.md` |
| DPAPI 鍵保護 | `secrets.json` v2 エンベロープ、Windows は DPAPI、旧形式の移行と `unreadable` 表示 | `secrets-dpapi-2026-10-26.md` |
| MCP OAuth（PKCE/DCR） | discovery + DCR + PKCE S256 + `mcp auth`、granted scope の保存と再利用 | `mcp-oauth-2026-10-26.md` |
| GAP-11 監査配線 | 監査仕様（YAML/JSON）を run/serve/parallel の完了判定に接続、不合格は完了にしない | `audit-wiring-2026-10-26.md` |
| GAP-13 plan 承認 | `session_plans` + `submit_plan`、CLI `plan` / `plan approve|revise|reject`、未承認 build の拒否 | `plan-approval-gate-2026-10-26.md` |
| plan モード Markdown | `plan_write` で `.md`/`.markdown` のみ、256 KiB 上限、checkpoint による undo | `plan-mode-markdown-2026-10-26.md` |
| リリースビルダ | `cmd/release` が exe/zip/`.sha256`/`update.json` を生成、`-publish` 時のみ `gh release create` | `release-github-2026-10-26.md` |
| ツールチェーンキャッシュ | `GOMODCACHE`/`GOCACHE`/`GOROOT` を読み取り専用で許可、書き込みは拒否 | `toolchain-cache-readonly-2026-10-26.md` |
| 保守 | bgjobs/shares/knowledge/audit/cache の掃除 | `retention-2026-10-24.md`, `retention-config-review-fix-2026-10-25.md` |
| API | 診断 API / ルート表同期 / スキーマ具体化 | `rm-p3-diagnostics-2026-10-24.md`, `api-schema-2026-10-24.md` |
| ゲート | G-PB-01〜12 登録 + 同一HEAD証跡（3件 pass / 9件 unverified） | `gates-gpb-2026-10-24.md`, `final-verification-2026-10-25.md` |

**引き続き UI（Astra）待ち**: RV-05（plan 承認の UI）, RV-06, RV-07, GAP-18/19/20/22/23/24 の UI 面。GAP-13 は backend（plan 承認 API/CLI・fail-closed build）まで完了し、UI のみ残る。GAP-14 は API のみで、CLI/UI の `/compact` が残る。
**保留**: RM-P2 配布はビルダ完了・実リリース未実施。D6 決定済み（GitHub Releases のみ・企業配布なし・署名なし・SHA-256 必須）。RM-P4 clean CI（Astra の未コミット解消待ち）、GitHub Actions（runner 未割当）。

## 2. 基礎機能チェックリスト

| # | 基礎機能 | Claude Code | Codex | opencode | dsh | CreateCode | CreateCode の根拠 / 欠落点 |
|---|---|---|---|---|---|---|---|
| 1 | ファイル read/write/edit | ● | ● | ● | ● | ● | `internal/tool/defaults.go:4-27` |
| 2 | シェル実行 + PTY | ● | ● | ● | ● | ● | `internal/tool/bash.go`、`internal/terminal`、ConPTY |
| 3 | grep / glob 検索ツール | ● | ◐（専用ツール無し） | ● | ● | ● | `internal/tool/grep.go`、`glob.go`、`tree.go` |
| 4 | Web 検索ツール | ● | ● | ● | ● | **○** | `internal/tool/defaults.go` に無し。`websearch` 相当の実装・依存も無し |
| 5 | Web 取得（URL→本文） | ● | ● | ● | ● | **○** | `internal/tool/browser.go` は headless render/dump のみ。fetch ツール無し |
| 6 | TODO / 計画ツール（モデルが更新） | ● | ●（`update_plan`） | ●（`todowrite`） | ● | **○** | `internal/tool/task.go` はサブエージェント。`TodoCard` は実行履歴の表示のみ |
| 7 | LSP（定義/参照/診断） | ● | −（公式資料に無し） | ● | ● | **○** | `plugin/claude.go:161,215` は `lspServers` を読むだけで実行しない |
| 8 | 自動フォーマッタ | ◐（hooks 経由） | − | ● | − | **◐** | `internal/tool/refactor.go:22` の `gofmt -r` のみ。書込後フック無し |
| 9 | 画像入力（vision） | ● | ●（`--image`） | ? | ● | **○** | `provider/openai.go:25-31` は Content が文字列のみ。カタログの vision は表示フラグだけ |
| 10 | Notebook 編集 | ● | ? | − | − | ○ | 非目標（v1 では扱わない） |
| 11 | MCP ツールのネイティブ公開 | ● | ● | ● | ● | ● | `internal/mcp/native.go:14-18`、`tool/mcp.go:135-165`（build モードで登録） |
| 12 | MCP transport（stdio/HTTP/SSE） | ●（+WS） | ● | ● | ● | ● | `internal/mcp/mcp.go:564-573`（ws は明示拒否） |
| 13 | MCP OAuth / DCR | ● | ● | ● | ? | **○** | `internal/mcp/http.go:145-146` が「OAuth is not configured」で打ち切り |
| 14 | MCP 設定ソース互換 | ● | ● | ● | − | ● | `internal/mcp/config.go:102-114`（`.mcp.json`/`.claude.json`/opencode 等） |
| 15 | MCP ツール単位の権限 | ● | ● | ● | ◐ | ● | `internal/approval/policy.go:263`、`catalog.go:120` |
| 16 | スキル（SKILL.md、探索・互換） | ● | ● | ● | ● | ● | `internal/skill/skill.go:47-73,120-131`（`.claude`/`.agents`/`.opencode`、祖先、plugin） |
| 17 | スキルの frontmatter 検証 | ● | ● | ● | ○ | **◐** | `skill.go:154-176` は name/description のみ。必須項目・正規表現制約の検査無し |
| 18 | カスタムコマンド（`/`） | ● | ◐（skills で代替） | ● | ● | ● | `internal/command/command.go:134-270`、`features/commands`、`/commands` |
| 19 | コマンドのテンプレート（`$ARGUMENTS`/`!`/`@`） | ● | − | ● | ◐ | ● | `command.go:197-270`（`!` は build モード + 権限ゲート） |
| 20 | hooks（ライフサイクルイベント） | ●（30+） | ●（13+） | ● | ● | **◐** | `internal/hooks` の対応イベントは Notification / SessionStart / Stop / UserPromptSubmit のみ。PreToolUse/PostToolUse/PreCompact は非対応 |
| 21 | プラグイン + マーケット | ● | ● | ◐ | ● | **◐** | `internal/plugin/claude.go`（探索・digest・trust）。マーケット/配布は無し |
| 22 | サブエージェント | ● | ● | ● | ● | ● | `internal/tool/task.go`、`agent/team.go`（team は未配線） |
| 23 | 権限 allow/ask/deny（パス/コマンド） | ● | ● | ● | ● | ● | `internal/approval/policy.go:55-90,303-340` |
| 24 | 権限モード（自動承認・bypass） | ● | ● | ● | ● | **◐** | ask/plan/build/architect + ポリシーのみ。「auto（分類器）」「bypass」相当は無し |
| 25 | OS サンドボックス | ● | ● | ○ | ● | **○** | ワークスペース境界（`tool/workspace.go`）のみ。FS/ネットワーク隔離は無し |
| 26 | 作業ディレクトリ外の許可（`--add-dir`） | ● | ● | ●（`external_directory`） | ● | **○** | `tool/workspace.go:97-99` は外側パスを一律拒否（許可設定が無い） |
| 27 | 自動 + 手動コンパクション | ● | ● | ● | ● | **◐** | 自動のみ（`agent/agent.go:724-805`）。手動 `/compact` のルート/コマンド無し |
| 28 | メモリ階層（CLAUDE.md/AGENTS.md） | ●（多層 + import） | ●（override + 32KiB） | ●（2 階層） | ● | **◐** | `main.go:3795` が `AGENTS.md` / `.createcode/AGENTS.md` / `.createcode/memory.md` を連結。階層・import・パス別 rules は無し（`internal/rules` は設定ベース） |
| 29 | セッション resume / fork | ● | ● | ● | ● | **◐** | resume は Run 限定（`--resume`）。fork は CLI のみ（`main.go:3251-3284`）、HTTP 無し |
| 30 | Plan モードの承認ゲート | ●（ExitPlanMode） | ●（`/plan`） | ● | ● | **○** | `agent/mode.go` に plan モードはあるが、計画を承認して build へ渡す UI/API が無い |
| 31 | ゴール / ループ自律実行 | ● | ● | ○ | ● | **◐** | CLI は `--goal/--done/--max-turns/--resume` 動作。UI は goal を表示するだけ（`App.tsx:1602`） |
| 32 | headless 実行（JSON/JSONL、schema） | ● | ● | ● | ● | **○** | `createcode run` に `--json`/`--output-format` 無し（usage は `main.go:561`）。`audit`/`onboard` 等の `--json` は別物 |
| 33 | バックグラウンド実行/監視 | ● | ● | − | ● | **◐** | Run は非同期（`/prompt` async + SSE）。モデルが起動する常駐ジョブツールは無し |
| 34 | OS 通知 / トレイ | ● | ● | ○ | ● | **○** | アプリ内 `/notifications` と Slack webhook のみ。トレイ・トースト無し（`desktop/main.go:35-52`） |
| 35 | 自動更新 / 版表示 | ● | ● | ●（`autoupdate`） | ● | **◐** | `internal/release` は CHANGELOG 解析と比較のみ。配布版の更新・版埋込は無し |
| 36 | onboarding / 診断 UI | ● | ●（`/doctor`） | ◐ | ● | **◐** | CLI `onboard`/`doctor` と `/doctor` API はあるが、デスクトップの初回導線・診断面は無し |
| 37 | ネイティブ provider と認証保存 | ●（Anthropic/Bedrock/Vertex） | ●（OpenAI/Bedrock 等） | ●（75+） | ●（5 系統） | **◐** | `internal/provider/openai.go` のみ（OpenAI 互換）。鍵は環境変数のみ（`config/config.go:107,265-277`） |
| 38 | HTTP API / SSE | ● | ●（app-server） | ●（+OpenAPI） | ● | ● | `cmd/createcode` 約 150 ハンドラ、`/events`、`/events/history` |
| 39 | OpenAPI / SDK / ACP | ◐（SDK） | ●（SDK + app-server） | ●（SDK + ACP + OpenAPI） | ●（SDK） | **○** | リポジトリ全体で該当実装なし |
| 40 | GitHub 連携（PR レビュー/mention） | ● | ● | ● | ● | **◐** | `internal/github` と `gh` CLI 連携はあるが、mention 起点のワークフローは無し |

## 3. 欠落の分類

現行 HEAD で「○（無し）」または「◐（基礎として不足）」のうち、コーディングエージェントとしての基礎を損なうものを 3 層に分ける。

### Tier 0: v1 までに埋める（基礎の欠落）

| ID | 項目 | 現状 | 導入内容 | 工数 |
|---|---|---|---|---|
| RV-01 | Web 取得ツール | ○ | `webfetch` 相当。HTML→テキスト、サイズ/時間上限、ドメイン許可、承認、SSRF 対策（loopback/メタデータ IP 拒否） | 1–2日 |
| RV-02 | Web 検索ツール | ○ | `websearch` 相当。検索プロバイダ（Brave/Tavily 等）を設定で選択。未設定ならツール非登録（偽の成功を返さない） | 2–3日 |
| RV-03 | TODO / 計画ツール | ○ | `update_plan` 相当のツールを追加し、既存 `TodoCard` と接続。Run に plan を永続化 | 1日 |
| RV-04 | 手動コンパクト | ◐ | `/compact` コマンド + `POST /api/v1/sessions/{id}/compact`（任意の focus 指示） | 0.5–1日 |
| RV-05 | Plan 承認ゲート | ○ | plan モードの出力を成果物として提示し、承認で build へ遷移。承認記録と再開 | 1–2日 |
| RV-06 | `@` メンション + ファイルツリー | ○ | 既存 `/files` API を使うツリー UI と `@` 補完。添付はパス投入のまま（実体アップロードは別項） | 1.5–2日 |
| RV-07 | OS 通知 / トレイ | ○ | Wails の通知 API で attention/completion を通知。トレイ常駐と終了時の扱いを定義 | 1日 |
| RV-08 | MCP OAuth | ○ | 計画 `docs/createcode-mcp-oauth-plan-2026-10.md`。401 で login 導線、トークンは DPAPI 保存 | 3–5日 |
| RV-09 | ネイティブ provider + 認証保存 | ◐ | Anthropic / Gemini のネイティブ実装と、鍵の DPAPI 保存（`auth login` 相当）。既存の OpenAI 互換は維持 | 3–5日 |
| RV-10 | headless JSON 出力 | ○ | `run --json` / `--output-format json/jsonl`、イベントの機械可読出力。CI 用の終了コード規約 | 1–2日 |
| RV-11 | 作業ディレクトリ外の許可 | ○ | `--add-dir` / 設定 `external_directory`。既定は拒否、明示許可のみ通す | 0.5–1日 |
| RV-12 | 画像入力 | ○ | provider の Content を parts 配列へ拡張し、貼り付け/添付から vision 入力。モデル非対応時は明示 | 2–3日 |

Tier 0 合計: 約 18–27 日（うち RV-08/RV-09 が過半。並列 2 本なら 2.5–3 週）。

実施状況（2026-10-24 時点、詳細は `docs/autonomy/parity-loop-2026-10-24.md`）:

| 項目 | 状態 |
|---|---|
| RV-01 Web 取得 | 実装済（テスト緑、実ネットワーク未検証） |
| RV-02 Web 検索 | 実装済（exa/tavily/brave/searxng、未設定なら非登録。`CREATECODE_SEARCH_LANG`/`_COUNTRY` で多言語指定。実キー未検証） |
| RV-03 TODO/計画 | 実装済（ツール＋plan イベント、UI 表示は未着手） |
| RV-10 headless JSON | 実装済（`--json`、テスト緑、jsonl は v1.1） |
| RV-11 外部ディレクトリ許可 | 実装済（`--add-dir` / `CREATECODE_ALLOW_DIRS` / `permissions.external_directory`、UI 導線は未着手） |
| 他 7 項目 | 未着手 |

検索プロバイダの外部状況（2026-10-24 時点の公式確認）:

- Yahoo! JAPAN: Web検索APIは現行一覧に無し（旧URLは404）。リアルタイム検索は存続するが API は法人向けランキング情報のみ。ウェブ検索自体が Google 提供のため、スクレイピングは採用しない。
- Google CSE: 新規受付終了、2027-01-01 停止。Bing Search API: 廃止。
- 採用候補: Brave（月 $5 無料クレジット）、SearXNG（自前・キー不要）、Exa、Tavily、Serper。
- Cloudflare AI Search: Workers Free で月 1,000 semantic + 1,000 full-text クエリ。ただし検索対象は自分の索引（アップロード/所有ドメイン/R2）で、一般Web検索ではない。**知識検索（RAG）**として別項目に置く。

### Tier 1: v1.1（競争力・品質）

LSP（5–10日） / 自動フォーマッタ（1–2日） / hooks イベント拡張（PreToolUse/PostToolUse/PreCompact、2–3日） / session fork の HTTP 化（0.5日） / メッセージ単位 rewind（2–3日） / キーバインド設定（2–3日） / OpenAPI 公開（0.5日） / ACP または app-server 相当の外部プロトコル（5–10日） / plugin マーケット（5–10日） / 配布後の自動更新（RM-P2 完了後、2–3日） / 知識検索（Cloudflare AI Search 等を任意設定、5–10日）

### Tier 2 / 非目標

Notebook 編集、SSH リモート実行、Web/モバイル UI、共有リンク、GitLab 連携、テレメトリ、i18n、エンタープライズ SSO、クラウド実行、IDE 拡張（v2 判断）。

### 既に優位な領域（維持）

サブエージェントの DAG/並列と worktree、承認 + チェックポイント、差分レビュー + 行コメント、アーカイブ/ゴミ箱/エクスポート、スケジュール/トリガー/webhook、MCP の trust digest、約 150 ルートの REST API と冪等キー。

## 4. ロードマップへの組み込み

`docs/archive/createcode-release-roadmap-2026-10.md` に **RM-P1B（基礎機能の補完）** を新設し、RM-P1（商品受け入れ）と並行させる。受け入れは既存機能の証拠づくり、RM-P1B は欠落の実装で、互いに競合しない。

| 段階 | 対象 | 前提 | 出口条件 |
|---|---|---|---|
| PB-A ツール/入力の基礎 | RV-01, RV-02, RV-03, RV-04, RV-06, RV-07, RV-10, RV-11 | D12（Tier0 範囲）承認 | 各ツールが実 API/実ブラウザで動作し、未設定時は「利用不可」を明示 |
| PB-B 拡張/安全の基礎 | RV-05, RV-08, RV-09, RV-12 | PB-A と並行可。RV-09 は D14 | MCP OAuth の実サーバ 1 件、provider 2 系統、plan 承認の実操作 |
| ゲート G-PB | Tier 0 全 12 項目 | PB-A/PB-B | 各項目が `fixed`（証拠付き）または承認済み `deferred`。`docs/release-gates.json` に G-PB-01〜12 を追加 |

週次への割当（`RM-P0` 完了後）:

- W2: RV-03, RV-04, RV-11（小さく閉じる）＋ RM-P1-A/B
- W3: RV-01, RV-02, RV-10 ＋ RM-P1-C/D
- W4: RV-06, RV-07 ＋ RM-P1-E/F
- W5: RV-05, RV-12 ＋ RM-P1-G/H
- W6: RV-08, RV-09（実装が重い。ここだけ 2 並列）＋ P2-A/B

RM-P1B が遅れた場合、RM-P2（配布物）には進めるが、RC 判定（RM-P4）には Tier 0 のクローズを必須とする。

## 5. 決定事項（追加）

| ID | 決定 | 推奨案 |
|---|---|---|
| D12 | Tier 0 の範囲 | **RV-01〜RV-12 を v1 必須**。ただし RV-08（MCP OAuth）と RV-09（native provider）は「実装」か「明示的非提供」を個別判断 |
| D13 | Web 検索/取得の外部依存 | **取得は自前実装（HTTP + ドメイン許可）、検索はプロバイダ API を設定で選択**。鍵未設定ならツール非登録 |
| D14 | ネイティブ provider | **Anthropic を先行、Gemini は次点**。鍵保存は DPAPI、環境変数も維持 |
| D15 | headless 出力の契約 | **`--output-format json/jsonl` を追加し、イベント種別は既存 SSE と同一語彙**。schema 出力は v1.1 |

## 6. 検証方法（欠落の再確認）

```powershell
$repo = "C:\src\createcode-autonomy"
# ツール登録一覧（Web/TODO/LSP が無いこと）
Select-String -Path "$repo\internal\tool\defaults.go" -Pattern '\{'
# MCP ネイティブ公開（あること）
Select-String -Path "$repo\internal\mcp\native.go" -Pattern 'mcp__'
# MCP OAuth（無いこと）
Select-String -Path "$repo\internal\mcp\http.go" -Pattern 'OAuth is not configured'
# 手動コンパクト（無いこと）
Select-String -Path "$repo\cmd\createcode\*.go" -Pattern '/compact','SetCompact' -SimpleMatch
# hooks の対応イベント
Select-String -Path "$repo\internal\hooks\claude_test.go" -Pattern 'want := \[\]string'
# headless 出力（無いこと）
Select-String -Path "$repo\cmd\createcode\main.go" -Pattern 'output-format'
```

実装後の受け入れは、ツールごとに「実 API + 実ブラウザ（または実 Wails）」の操作記録を `docs/release-gates.json` の G-PB-xx に紐づける。ユニットテストだけでは閉じない。

## 7. 未確認事項

- opencode の画像入力・Notebook 対応（公式資料で確認できず）。
- dsh の MCP OAuth 対応（`docs/subsystems/mcp.md` に記述を確認できていない）。
- Codex の LSP 対応（公式ドキュメントに記載無し。実装があるかは未確認）。
- Claude Code の ACP 対応（公式に記載無し）。
- CreateCode の `team`（`RunTeam`）が製品経路で使われているか（非テスト呼び出しが見当たらない）。

## 8. 全ギャップ台帳（他エージェントにあり、CreateCode に無い/不足）

対象は Claude Code / Codex / opencode / dsh / teapot。RV-xx は Tier 0（v1 必須）、GAP-xx は Tier 1 以降。状態は 2026-10-24。

| ID | 機能 | 現状 | 目標 | 元 | 見積 |
|---|---|---|---|---|---|
| GAP-01 | LSP（定義/参照/診断） | ○ | v1.1 | CC/OC/DSH | 5–10日 |
| GAP-02 | 書込後の自動フォーマット | ◐（gofmt -r のみ） | v1.1 | OC/teapot | 1–2日 |
| GAP-03 | hooks の PreToolUse/PostToolUse/PreCompact | ◐（4イベントのみ） | v1.1 | CC/CX/OC/DSH | 2–3日 |
| GAP-04 | MCP OAuth / DCR | 実装済（PKCE/DCR/refresh） | v1 | CC/CX/OC | 3–5日 |
| GAP-05 | MCP resources / prompts の公開 | ○（tools のみ） | v1.1 | CC/OC | 2–3日 |
| GAP-06 | スキル frontmatter の厳格検証 | 実装済（不正な宣言はスキップ） | v1.1 | CC/CX/OC | 0.5日 |
| GAP-07 | プラグインマーケット/配布 | ◐（探索のみ） | v2 | CC/CX/DSH | 5–10日 |
| GAP-08 | サブエージェント personas / 参照fork | ◐（task のみ） | v1.1 | teapot | 2–3日 |
| GAP-09 | 子待機（idle park / wait_children） | ○ | v1.1 | teapot | 1–2日 |
| GAP-10 | API キーのローテーション（429/402/403） | 実装済（`CREATECODE_API_KEYS`） | v1.1 | teapot | 0.5–1日 |
| GAP-11 | ゴール完了の独立監査（fail-closed） | ○ | v1.1 | teapot | 2–3日 |
| GAP-12 | 自動継続ナッジ（idle/上限後） | ◐（--max-turns のみ） | v1.1 | teapot/CC | 1–2日 |
| GAP-13 | plan 承認ゲート | ○（RV-05） | v1 | CC/CX/OC/DSH | 1–2日 |
| GAP-14 | 手動コンパクト | ◐（RV-04） | v1 | CC/CX/OC/DSH | 0.5–1日 |
| GAP-15 | トークン予算ベースの compaction | ◐（件数ベース） | v1.1 | teapot/CC | 2–3日 |
| GAP-16 | メモリ階層/import、decisions/feedback ファイル | ◐ | v1.1 | CC/teapot | 2–3日 |
| GAP-17 | メッセージ単位 rewind | ◐（checkpoint 単位） | v1.1 | CC/CX | 2–3日 |
| GAP-18 | ファイルツリー UI + インライン編集(409) | ◐（API のみ） | v1.1 | teapot/OC | 3–5日 |
| GAP-19 | `@` メンション + 添付 UI | ○（RV-06） | v1 | CC/CX/OC | 1.5–2日 |
| GAP-20 | OS 通知 / トレイ | ○（RV-07） | v1 | CC/CX/DSH/teapot | 1日 |
| GAP-21 | 自動更新 / 版表示 | ◐（解析のみ） | v1.1 | CC/CX/OC/DSH | 2–3日 |
| GAP-22 | onboarding UI | ◐（CLI のみ） | v1 | CC/CX/DSH/teapot | 1–1.5日 |
| GAP-23 | 診断/サポート UI | ◐（doctor のみ） | v1 | CC/CX/OC/teapot | 1日 |
| GAP-24 | キーバインド設定 / コマンドパレット | ○ | v1.1 | OC/CC | 2–3日 |
| GAP-25 | i18n | ○ | v2 | OC | 3–5日 |
| GAP-26 | ACP / app-server 相当 | ○ | v2 | OC/CX/teapot | 5–10日 |
| GAP-27 | OpenAPI / SDK | ○ | v2 | OC/CX/CC | 3–5日 |
| GAP-28 | native provider（Anthropic/Gemini）+ 鍵保存 | native 2種 実装済（鍵保存は未） | v1 | CC/CX/OC/DSH | 3–5日 |
| GAP-29 | 画像入力（vision） | ○（RV-12） | v1 | CC/CX/DSH/teapot | 2–3日 |
| GAP-30 | 常駐バックグラウンドジョブのツール | ◐（run は非同期） | v1.1 | CC/CX/teapot | 2–3日 |
| GAP-31 | Notebook 編集 | ○ | v2 | CC | 5–10日 |
| GAP-32 | SSH リモート実行 | ○ | v2 | CC | 5–10日 |
| GAP-33 | 共有リンク | ○ | v2 | OC | 2–3日 |
| GAP-34 | OS サンドボックス | ○ | v2 | CC/CX/DSH | 10日+ |
| GAP-35 | GitHub mention/PR 起点のワークフロー | ◐ | v1.1 | CC/CX/OC/DSH | 2–3日 |
| GAP-36 | クラッシュ収集/テレメトリ | ○ | 非目標（D5） | CC/CX/OC | — |
| GAP-37 | 自動承認モード（分類器/bypass） | ◐（policy のみ） | v1.1 | CC/CX/OC/DSH | 3–5日 |
| GAP-38 | ユーザーへの質問ツール（ask_user） | ○ | v1.1 | teapot/OC | 1日 |
| GAP-39 | EditorConfig 準拠 | 実装済（EOL/final newline） | v1.1 | teapot | 1日 |
| GAP-40 | 画像リサイズ（アップロード前） | ○ | v1.1 | teapot | 0.5日 |
| GAP-41 | メタツールの型付き完全性（実装事故防止） | n/a | v1.1 | teapot | 0.5日 |
| GAP-42 | 知識検索（Cloudflare AI Search 等） | ○ | v1.1 | 任意 | 5–10日 |
| GAP-43 | 追加の検索アダプタ（Serper/DeepSeek） | ◐（Serper 追加。DeepSeek 未） | 任意 | — | 各0.5日 |

注: 「元」は初出製品。CC=Claude Code, CX=Codex, OC=opencode, DSH=DeepSeek Harness, teapot=akku1139/teapot。