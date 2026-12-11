# DeepSeek Harness (dsh) 機能インベントリ

- 対象: `C:\Users\dev\AppData\Local\Temp\opencode\dsh`（shallow clone, branch `master`, commit `687f282e8625c6b8d11ff58211a90524be2e4317`, 2026-10-17, merge PR #6408 `release-dsh-0.2.1-rc.2`）, version `0.2.1-rc.2`
- 取得日: 2026-10-23
- 方法: `docs/`（`architecture.md`, `subsystems/*`, `user/guide/*`, `user/develop/*`, 生成カタログ）、`apps/{cli,desktop,web}` の実装、`packages/**/README.md` と `package.json`、`packages/bundle/*/cordis.patch.yml` を直接読解。検索は PowerShell `Select-String`（`rg` 不在）。
- 注意:
  - `docs/tool-catalog.md`, `docs/config-catalog.md`, `docs/persistence-catalog.md`, `docs/cli-help.md`, `docs/subsystems/*.md` の一部は**生成物**（`pnpm run gen-*` / `verify-*` で鮮度検査）。根拠としては有効だが「コード著者による手書き仕様」ではない。
  - 名称と実体が一致しない例: プラグイン id `session-log-download` の実体は `packages/session-query/session-log-export`。
  - `dsh tui` は CLI ヘルプの**例**であり、出荷プロファイルは `web` / `headless` / `sdk` / `sdk-minimal` / `acp` の5つのみ（TUI プロファイルは非同梱）。
  - 本ファイルはコード変更を含まない調査成果物。

## アーキテクチャ

| 層 | 実装 | 根拠 |
|---|---|---|
| シェル/配布 | npm パッケージ群 + Electron デスクトップ + Vite Web。Node `^22.19.0 \|\| >=24`、pnpm@11.28.5 | `package.json`, `apps/desktop/package.json`, `apps/web/package.json` |
| デスクトップホスト | Electron メインプロセス（`apps/desktop`）+ 別プロセス host（`apps/desktop-host`）。`nodeIntegration:false` / `contextIsolation:true` / `sandbox:true` | `apps/desktop/src/main.ts:233-235`, `apps/desktop-host/` |
| Web フロント | Vite エントリ → `@deepseek-ai/dsh-client-web` が Host 提供の boot graph からクライアントプラグインを全活性化してからマウント | `apps/web/src/main.ts`, `packages/client/web/README.md` |
| プラグインランタイム | Cordis。プロファイル = バンドル patch の順序付きスタック。特権コアなし（サービス・型付きイベント・可逆エフェクト） | `README.md`, `docs/architecture.md`, `apps/cli/reference/README.md` |
| IPC/トランスポート | `__DSH_TRANSPORT__`（`ownsHost`, `streamBaseUrl`）+ Connection RPC `/api` + webserver。Typert ゲートウェイが `@Remote`/`@RemoteScope` から Host/Client 契約を生成 | `apps/web/src/main.ts`, `docs/api-gateway.md`, `docs/subsystems/web-server.md` |
| 設定保存 | Cordis patch（`cordis.patch.yml`）。`config-editor` が patch を書き戻す。ホーム設定 `$DSH_HOME/cordis.patch.yml` はプロファイル層より優先 | `docs/subsystems/settings.md`, `packages/boot/config-editor`, `apps/cli/reference/README.md` |
| データ永続 | セッションログ JSONL（`session-persistence-jsonl`）+ SQLite クエリ/投影（`session-query-sqlite`, `session-projection-cache`）+ JSON ストレージ（`storage-json`） | `packages/bundle/base/cordis.patch.yml`, `packages/session/*`, `docs/persistence-catalog.md` |
| 秘密情報 | `$DSH_HOME/.credentials.yaml` のローカル資格情報ストア（OS ユーザーのみ読取） | `packages/credentials/credentials-local/README.md`, `docs/user/guide/providers.md` |
| 更新 | electron-updater + チャネル（`latest`/`nightly`）+ 強制更新ポリシー（platform/bundled version/arch/channel の identity） | `apps/desktop/src/update-coordinator.ts`, `update-channel.ts`, `mandatory-update-policy.ts` |
| テレメトリ | OTel サービス + プロダクト分析 + インストール単位の匿名 UUID | `docs/subsystems/otel.md`, `packages/identity/anonymous-user-id/README.md` |

## 機能インベントリ

| 機能領域 | 機能 | 根拠 |
|---|---|---|
| アプリ | Web UI（ブラウザで会話・ワークスペース選択・モデル設定、`http://127.0.0.1:3080` を自動オープン、`--no-open`） | `docs/user/guide/index.md`, `README.md` |
| アプリ | Electron デスクトップ（Windows / macOS、macOS は vibrancy `sidebar`・traffic light 位置指定、Windows は titleBarOverlay） | `apps/desktop/src/main.ts:209-260` |
| アプリ | PWA マニフェスト（name "DeepSeek Harness", short_name "DSH", `display: fullscreen`。service worker は未確認） | `apps/web/public/manifest.webmanifest` |
| アプリ | CLI ランチャー `dsh`（`--profile`, `--from-default-profile`, `--patch`, `--dump-config`, `--dump-config-schema`, `--dump-default-config`） | `apps/cli/src/args.ts:171`, `docs/cli-help.md` |
| アプリ | 非対話モード（`headless` で 1 セッション・最終回答出力、`acp` で Agent Client Protocol、`sdk`/`sdk-minimal` で JSON-RPC stdio） | `docs/cli-help.md`, `apps/cli/README.md`, `packages/sdk` |
| アプリ | Python SDK（公開パッケージ、同梱 minimal プロファイル起動） | `docs/user/guide/python-sdk.md` |
| アプリ | Web Worker 実行（harness 全体を 1 つの Worker 内で起動、preview 配布向け） | `packages/experimental/webworker-runtime/README.md` |
| アプリ | リバースプロキシ配下での公開（`--public-url`, `--trusted-host`） | `docs/user/guide/public-deployments.md` |
| アプリ | 標準プロキシ環境変数（`HTTPS_PROXY`/`HTTP_PROXY`）対応 | `docs/user/guide/network-proxy.md` |
| デスクトップ | システムトレイ（Windows 常駐、開く/終了、ローカライズされた tooltip） | `apps/desktop/src/tray.ts` |
| デスクトップ | プロセス管理（単一インスタンス、クラッシュレポート、終了確認、バックグラウンド継続の事前通知） | `apps/desktop/src/{single-instance,crash-report,quit-confirmation,background-notice}.ts` |
| デスクトップ | 自動更新と強制更新（feed polling・nightly/latest・ダウンロード準備状態・semver 比較・ダイアログ/ジャーナル/オーバーレイ） | `apps/desktop/src/{update-schedule,update-channel,update-coordinator,mandatory-update-policy,mandatory-update-overlay,update-dialog,update-journal}.ts` |
| デスクトップ | 初回起動ウィザード・プロジェクト管理 | `apps/desktop/src/{welcome-window,welcome-backend,project-manager}.ts` |
| デスクトップ | OS 統合（ネイティブのフォルダ選択ダイアログ、マイク権限の要求・管理） | `apps/desktop/src/{directory-picker,microphone-permissions}.ts`, `packages/host/directory-picker-native` |
| デスクトップ | OS 通知（強制更新の準備完了時） | `apps/desktop/src/update-attention.ts:42` |
| デスクトップ | キーボード入出力のブリッジ（メニューアクセラレータ/グローバル） | `apps/desktop/src/{keyboard,keybindings}.ts` |
| 設定 | Settings パネル（サイドバー導線・接続リトライ・初回オンボーディング・機能別セクション登録） | `packages/client/ui-settings-general/README.md` |
| 設定 | モデル設定（Settings → Models。DeepSeek カード + 第三者プロバイダー追加 `anthropic`/`openai`/`moonshotai`/`zai`、env 検出ヒント） | `docs/user/guide/providers.md`, `packages/client/ui-settings-models` |
| 設定 | アカウントと人を介した資格情報取得（ブラウザサインイン/サインアウト、コード入力・質問、開始サーフェスにのみ通知） | `packages/credentials/{deepseek-account,deepseek-account-platform,authorization}/README.md`, `packages/client/ui-settings-account` |
| 設定 | 資格情報ストア（値を設定ファイルに書かず名前参照、優先順位: 保存ファイル > 起動 env > project `.env` > home `.env`） | `packages/credentials/credentials{,-local}/README.md` |
| 設定 | セッションログのアップロード可否（DeepSeek API 利用時、変更即保存） | `packages/client/ui-settings-session-log/README.md` |
| 設定 | シェル / エージェントループ / サブエージェント / プラグイン在庫の各設定ページ | `packages/bundle/web-app/cordis.patch.yml`（`ui-settings-{shell,agent-loop,subagent,plugin-inventory}`） |
| 設定 | Web 検索プロバイダー設定（DeepSeek Messages と Search&Fetch API の切替、key/endpoint/上限。key は credentials 経由） | `packages/client/ui-settings-web-search/README.md` |
| 設定 | 設定の永続化と機密フィールドのマスク（`update`/`replace`/`mutate`、stale revision 拒否） | `docs/subsystems/settings.md` |
| 設定 | テーマ（light/dark/system、本文/コード/ターミナルのフォントとサイズ、`--dsw-*` トークン、第三者テーマ） | `packages/client/ui-theme/README.md` |
| 設定 | キーバインド（デスクトップ/Web 別の既定、ユーザー上書きの永続化、プラグイン由来コマンドの自動失効） | `packages/client/shortcuts/README.md`, `packages/client/ui-shortcuts/README.md` |
| 設定 | ロケール/i18n（英語・中国語のドキュメント/UI、`locale` パッケージ） | `docs/i18n/`, `packages/client/locale`, `docs/*.zh.md` |
| プラグイン | プラグイン = `apply(ctx)` を export する TS モジュール（サービス/イベント/エフェクトを登録） | `docs/user/develop/basic/index.md` |
| プラグイン | バンドル（`dsh.bundle.patch`）とプロファイル（`dsh.profile.bundles`）の二種マニフェスト | `docs/user/develop/basic/publish.md:13-14,42,94` |
| プラグイン | 合成順: バンドル patch（リスト順）→ プロファイル patch → `$DSH_HOME/cordis.patch.yml` → `--patch` の順、後勝ち | `apps/cli/reference/README.md` |
| プラグイン | ローカルプラグインの `--patch`  overlay 読み込み（絶対パス必須） | `docs/user/develop/basic/index.md` |
| プラグイン | プラグインマネージャ（install/remove/why を pnpm に転送、再起動理由・互換性・`engines.dsh` 判定） | `apps/cli/README.md`, `packages/boot/plugin-manager/src/types.ts` |
| プラグイン | クライアントプラグイン（`dsh.client` 宣言: `platform`/`inject`/`external`/`immediately`、`./client` export） | `docs/subsystems/client-modules.md`, `packages/client/modules/src/client/manifest.ts:165-186` |
| プラグイン | Web UI への寄与は型付き Slot 合成（未宣言 slot への登録は活性化時に失敗、dispose で再帰的に消える） | `docs/subsystems/slots.md` |
| プラグイン | プラグインマーケット（公式 JSON インデックス + Discover タブ、実験的なカスタムマーケット追加、既定オフ） | `docs/user/guide/plugin-market.md`, `packages/experimental/plugin-market-bundle/README.md` |
| プラグイン | 同梱プラグイン一覧と在庫（Built-in plugins 設定、バージョン非互換の可視化） | `packages/client/ui-settings-plugins/README.md`, `packages/host/plugin-inventory`, `packages/boot/plugin-manager/src/types.ts` |
| プラグイン | HMR（設定変更の監視・クライアント側ホットリロード） | `packages/boot/hmr`, `packages/client/hmr`, `apps/cli/reference/README.md` |
| プラグイン | Cordis 構成の内省ツール（`cordis_inspect_list` / `cordis_inspect_query`） | `docs/tool-catalog.md:784,797` |
| プラグイン | 開発者ツール（Chrome DevTools 接続、Host/Client コンソール・Host fetch 記録・共有 Cordis ツリー） | `packages/experimental/inspector/README.md` |
| エージェント | エージェントループとイベントソーシッドなセッションログ（6 パッケージ構成） | `docs/subsystems/core.md` |
| エージェント | エージェントプリセットとレジストリ（同梱 `standard`/`cordis`/`ptc`/`minimal`、セッションが1つ選択、ツール/プロンプト節/スキルの宣言的合成、失敗定義の可視化、遅延ロード） | `packages/bundle/web-app/presets/*.patch.yml`, `packages/preset/{agent-preset,agent-preset-registry}/README.md` |
| エージェント | ペルソナ行と指示ファイル読み込み（`You are a coding agent powered by the {{model}} model.`、`agent-instructions` 上限 65536 バイト） | `packages/preset/persona`, `packages/bundle/web-app/presets/standard.patch.yml` |
| エージェント | サブエージェント（spawn / fork / 一覧 / 制御、in-process 実行） | `docs/tool-catalog.md:784`, `packages/bundle/base/cordis.patch.yml`（`tool-subagent*`） |
| エージェント | エージェントチーム（roster・タスクボード・メールボックスのセッション投影） | `docs/subsystems/agent-team.md:125` |
| エージェント | ワークフロー（モデル生成 JS が多数のサブエージェントを編成、バックグラウンド実行可） | `packages/workflow/tool-workflow/README.md` |
| エージェント | Ralph（同一目的に対し新鮮な子エージェントを反復、ラウンド上限） | `packages/experimental/tool-ralph/README.md` |
| エージェント | PTC（モデル生成プログラムからツール呼び出し。TypeScript と実験的 Python 3.10+） | `packages/ptc-runtime`, `packages/experimental/ptc-runtime-python/README.md` |
| エージェント | ゴール（永続ゴール、作成/取得/更新、編集・一時停止・再開・消去 UI） | `docs/tool-catalog.md:1343,1368,1381`, `packages/client/ui-goal/README.md` |
| エージェント | プランモード（`/plan` で計画→右サイドバーでレビュー→承認/却下、Turn 成果物から再表示） | `packages/client/ui-plan/README.md`, `packages/plan/plan-mode` |
| エージェント | TODO 管理ツール | `packages/todo/tool-todo`, `docs/tool-catalog.md` |
| エージェント | コンテキスト圧縮（`compaction-basic`, `/compact`, 結果プルーナー） | `packages/bundle/base/cordis.patch.yml`, `docs/subsystems/compaction.md` |
| エージェント | スキル（`/name` で発動、`Instructions` カード表示、スキルバッジ配布） | `packages/client/ui-skill/README.md`, `packages/experimental/skill-badge` |
| エージェント | 推論の翻訳（Bing 既定 / Google、表示のみで原文保持、既定オフ） | `packages/experimental/cot-translation-bundle/README.md` |
| エージェント | 自動レビュー（各ツール呼び出し前に別モデルが可否判定、既定オフ・実験） | `packages/experimental/auto-review/README.md` |
| ツール実行 | Bash/PowerShell ツールと永続シェル（win32 では pwsh、非 win32 では bash を有効化。`persistent-shell`, `pty`, `persistent-bash/pwsh`） | `packages/bundle/web-app/presets/{standard,minimal}.patch.yml`, `docs/tool-catalog.md:652,740` |
| ツール実行 | ターミナル（汎用ツール6種 open/read/send/signal/list/close※実験・既定オフ、右サイドバー UI はシェル選択・タブ改名・リロード後のプロセス復帰） | `packages/experimental/terminal-bundle/README.md`, `docs/tool-catalog.md:1178-1304`, `packages/client/ui-sidebar-terminal/README.md` |
| ツール実行 | ファイル操作（`read`/`write`/`edit`/`str_replace_editor`/`glob`/`grep`/`read_image`） | `docs/tool-catalog.md:895,1001,1036,1065,1086,1118,1143` |
| ツール実行 | バックグラウンドジョブ（`<kind>-<short-uuid>`、出力読み取り/待機/取消、セッション所有） | `packages/jobs/jobs/README.md`, `packages/client/ui-jobs/README.md` |
| ツール実行 | スケジュール（単発/固定間隔/毎日/毎週/cron、再起動後も保持、最新の取りこぼし1回のみ） | `packages/schedule/schedule/README.md`, `docs/user/guide/schedule.md` |
| ツール実行 | Web 検索とページ取得（`web_search`/`web_fetch`、外部テキストを untrusted 扱い、provider 不在時は構造化エラー） | `docs/subsystems/web.md`, `packages/web/tool-web/README.md` |
| ツール実行 | LSP ツール（言語サーバー連携、`lsp`） | `docs/tool-catalog.md:1730`, `packages/lsp` |
| ツール実行 | 過去セッションの検索/クエリ（読み取り専用、`cwd` 一致時のみ横断可、実験・既定オフ） | `packages/experimental/tool-session-query/README.md`, `packages/experimental/session-search/README.md` |
| ツール実行 | セッションログの ZIP ダウンロード（`Download session log` と `/export`） | `packages/session-query/session-log-export/README.md` |
| ツール実行 | セッション統計とターンアウトライン（全期間の turn/step 数・各所要時間、未ロードターンへの移動・プロンプト/回答プレビュー） | `packages/session/{session-stats,session-turn-outline}/README.md` |
| セキュリティ | 承認フローと承認 UI（`ctx.approval`, `ask`/`never`, `allowed-once`/`rejected`/`cancelled`/`unavailable`, 失敗時 fail-closed、許可/拒否/プリセット切替） | `docs/subsystems/approval.md`, `packages/client/{ui-approval,ui-permission}` |
| セキュリティ | 権限プリセット（`workspace-write` + ask / `danger-full-access` + never、`custom`/`auto` は予約） | `docs/subsystems/permission-presets.md` |
| セキュリティ | サンドボックス（`read-only`/`workspace-write`/`danger-full-access`、強制は `full`/`partial`、Windows ACL は部分対応） | `docs/subsystems/sandbox.md` |
| セキュリティ | 認可付き Fetch ルート（セッションログ書き出し等） | `packages/session-query/session-log-export/README.md` |
| セキュリティ | シークレットマスク（送信済みテキスト中の API キー等を表示上のみマスク、コピー/モデル入力は原文） | `packages/client/ui-secret-mask/README.md` |
| 外部連携 | MCP クライアント（opt-in、stdio/Streamable HTTP、`mcp__<server>__<tool>`、旧リビジョン併存。第三者メモリサーバーの参照構成は既定オフ） | `docs/subsystems/mcp.md`, `packages/mcp/mcp-client`, `docs/user/guide/mcp-memory.md` |
| 外部連携 | GitHub webhook からのレビューセッション生成（draft→ready、読み取り専用プロンプト。汎用 webhook 実装も同梱） | `docs/user/guide/github-review.md`, `packages/experimental/{webhook-github,webhook}` |
| 外部連携 | フック（Claude Code `hooks.json` / Codex hooks。prompt・tool の block、文脈注入、追加 step） | `packages/experimental/{hook-protocol,hooks-codex,claude-code-mods}/README.md` |
| 外部連携 | Chromium 自動化（Stagehand、タブ・スクリーンショット・act/extract） | `packages/experimental/browser-use-stagehand-native/README.md`, `docs/tool-catalog.md:256-433` |
| 外部連携 | デスクトップ自動操作（Cua Driver、ウィンドウ検査・操作） | `packages/experimental/computer-use-cua-driver-native/README.md` |
| 外部連携 | SSH リモート | `packages/ssh` |
| 外部連携 | Git worktree ツール | `packages/experimental/tool-worktree`, `packages/experimental/worktree` |
| 会話 UI | チャット表示（作業詳細の表示モード、履歴画像、スクロール位置復元、steering/queued 送信） | `packages/client/ui-chat/README.md` |
| 会話 UI | `/` コマンド（ポップアップ選択・クライアントアクション・Host コマンド入力・直接実行） | `packages/client/ui-commands/README.md` |
| 会話 UI | `@` 参照（ファイル/フォルダ/セッション、原子的参照挿入、セッション参照の検証） | `packages/client/ui-{input-trigger,reference}/README.md` |
| 会話 UI | 添付（ドラフトレール、全画面ドロップ、画像ライトボックス、アップロード状態） | `packages/client/ui-attachment/README.md` |
| 会話 UI | 3 カラム AppFrame と `ctx.layout`（右カラムが先に譲る、全画面占有） | `packages/client/ui-layout/README.md` |
| 会話 UI | ファイルツリー（workspace 監視で自動更新） | `packages/client/ui-sidebar-files/README.md` |
| 会話 UI | ドキュメントプレビュー（Markdown/コード/PDF/HTML/画像/表計算、Word/PowerPoint はローカルで PDF 変換） | `packages/client/ui-sidebar-documentpreview/README.md`, `packages/document/office-to-pdf` |
| 会話 UI | サイドバー内ブラウザ（Web は iframe、Desktop は `<webview>`、loopback 可） | `packages/client/ui-sidebar-browser/README.md` |
| 会話 UI | Trajectory タブ（turn/step 境界、レコード検査、可視行のみ描画、追従スクロール） | `packages/client/ui-trajectory/README.md` |
| 会話 UI | セッションカタログと自動タイトル（実行状態・サブエージェント行、LLM によるタイトル生成・全プロンプト版も） | `packages/client/ui-session/README.md`, `packages/session/session-title*`, `packages/experimental/session-title-all-prompts-llm` |
| 会話 UI | セッションログ/チャット構造の生ログ閲覧（開発者ツール bundle） | `packages/experimental/session-inspector/README.md` |
| 会話 UI | ワークフロー実行の可視化（run→phase→member、状態のみ） | `packages/client/ui-workflow-run/README.md` |
| 会話 UI | メッセージ/コマンドのフィードバック収集 | `packages/feedback`, `packages/client/ui-message-feedback` |
| 会話 UI | アプリで開く（セッションワークスペース/プレビュー中ファイルを既定アプリで開く、ホスト能力が無ければ非表示） | `packages/client/ui-open-in-app/README.md` |
| 会話 UI | 音声入力（実験、ローカル sensevoice / API STT、WAV PCM16） | `docs/subsystems/voice-input.md`, `packages/experimental/voice-input-bundle` |
| 会話 UI | ブランド表示（公式ビルドのみ DeepSeek Harness 名/マーク、他は魚マーク + local-build 表示） | `packages/client/ui-brand-official/README.md` |
| 運用 | OTel テレメトリ（`ctx.otel`、Host アダプタとセッション単位の OTel 送出） | `docs/subsystems/otel.md`, `packages/session/session-telemetry-otel` |
| 運用 | プロダクト分析（Web/デスクトップのクライアント側イベント） | `packages/client/product-analytics`, `packages/bundle/web-app/cordis.patch.yml` |
| 運用 | インストール単位の匿名 ID（`$DSH_HOME/.anonymous-user-id`、削除で再生成） | `packages/identity/anonymous-user-id/README.md` |
| 開発 | テスト基盤（生成カタログの鮮度検証、リポジトリ横断テスト手順） | `docs/testing.md`, `docs/AGENTS.md` |
| 開発 | 設定スキーマのダンプ（`--dump-config-schema`、JSON Schema） | `apps/cli/src/dump-config-schema.ts`, `docs/cli-help.md` |

## プラグイン機構の詳細

### マニフェスト記述子（`package.json` の `dsh` キー）

| フィールド | 意味 | 根拠 |
|---|---|---|
| `dsh.bundle.patch` | バンドルが提供する patch ファイル（単一または順序付き配列） | `docs/user/develop/basic/publish.md:42,64` |
| `dsh.profile.bundles` | プロファイルを構成するバンドルの順序付きリスト | `docs/user/develop/basic/publish.md:94` |
| `engines.dsh` | 対応する DSH の SemVer レンジ（例 `>=0.2.0 <0.3.0`）。非互換はマネージャが検出 | `docs/user/develop/basic/publish.md:66`, `packages/boot/plugin-manager/src/types.ts` |
| `dsh.client.platform` | クライアントバンドルの対象プラットフォーム（文字列） | `packages/client/modules/src/client/manifest.ts:180` |
| `dsh.client.inject` | このエントリの実体化前に到着すべきパッケージ行 | `manifest.ts:182` |
| `dsh.client.external` | 外部モジュール要求（自パッケージは宣言不可） | `manifest.ts:183,529` |
| `dsh.client.immediately` | stage-one プリフェッチ対象か（boolean） | `manifest.ts:185` |
| パッケージ `exports["./client"]` | クライアントバンドルの実体。無い場合は起動時エラー | `packages/client/modules/src/index.ts:868` |

プラグイン本体は `export const name` と `export function apply(ctx: Context)` を持つ TypeScript モジュール（`docs/user/develop/basic/index.md`）。設定は `cordis.yml` / `cordis.patch.yml` の行として与え、`id` と `name`（パッケージ名または絶対パス）で参照する。

### 探索・合成・活性化

- 探索: プロファイルディレクトリの `package.json` 依存（pnpm）と `dsh.profile.bundles`。バンドル解決は「インストール済み優先、次にプロファイルディレクトリ」（`apps/cli/reference/README.md`）。
- 合成: バンドル patch をリスト順 → プロファイル patch → ホーム `cordis.patch.yml` → `--patch` の順に重ね、行単位で後勝ち。patch は行の `config` 全体を置換し、行の挿入も可能（同）。
- 活性化: Cordis が依存順に `apply` を呼ぶ。`ctx` から登録したサービス・イベント購読・UI スロットはすべて可逆エフェクトで、プラグイン dispose で再帰的に解除（`docs/subsystems/slots.md`, `docs/architecture.md`）。
- クライアント側: Host が `dsh.client` 宣言を走査して `window.__DSH_BOOT__` のエントリグラフを構成し、`/plugins` 配下で combo スクリプトとして配信、全エントリ活性化後にマウント（`docs/subsystems/client-modules.md`, `packages/client/web/README.md`）。
- 設定変更の反映: HMR が監視対象を決め、未対応時はプラグインマネージャが再起動理由（`no-hmr`/`package-moved`/`host-module`/`unmanaged-plugin`/`module-comparison`）を返す（`packages/boot/plugin-manager/src/types.ts`）。

### プラグインが追加できるもの（確認できた範囲）

| 追加対象 | 手段 | 根拠 |
|---|---|---|
| ツール（モデルから呼べる関数） | `ctx.tools` への登録。カタログに package 単位で載る | `docs/tool-catalog.md`, `docs/subsystems/core.md` |
| スラッシュコマンド | Host コマンド登録、または `ctx.commandUi` でポップアップ/アクションを寄与 | `packages/client/ui-commands/README.md` |
| UI（パネル・タブ・設定行・入力欄の部品） | `ctx.slots.register()` / `inject()`（宣言済み slot のみ） | `docs/subsystems/slots.md` |
| 設定ページ・設定行 | Settings へのセクション/行の寄与、`ctx.settings` のフォーム名前空間 | `packages/client/ui-settings-general/README.md`, `docs/subsystems/settings.md` |
| モデルプロバイダー | LLM プロバイダー実装 + 資格情報解決の登録 | `packages/llm/llm-pi-ai/README.md`, `docs/user/guide/providers.md` |
| 承認/権限の実装 | `ctx.approval` / `ctx.userQuestions` の実装差し替え・プリセット定義 | `docs/subsystems/approval.md`, `permission-presets.md` |
| スキル | `skill-filesystem` 経由のスキルカタログ登録、`/name` で発動 | `packages/skill/*`, `packages/client/ui-skill/README.md` |
| エージェント構成 | プリセット（ツール集合・プロンプト節・スキル）の宣言 | `packages/preset/agent-preset-registry/README.md` |
| 背景サービス/イベント | Cordis サービスと型付きイベントの提供・購読 | `docs/event-producer-consumer.md` |
| テーマ | エイリアストークンの上書き（`ctx.theme`） | `packages/client/ui-theme/README.md` |

## 明らかに無いもの

| 機能 | 判定 | 検索方法 |
|---|---|---|
| モバイルアプリ（iOS/Android） | 無い | `packages`/`apps`/`docs` 全体で `react-native`, `capacitor` を `Select-String` → 0 件。`apps/` に mobile 系ディレクトリ無し |
| 読み上げ（TTS） | 無い | `text-to-speech`, `tts` → 0 件（音声入力 STT のみ存在） |
| 画像生成 | 無い | `dall-e`, `imagegen` → 0 件。画像は添付・読み取り・スクリーンショットのみ |
| OCR | 無い | `ocr` 17 件はすべて `core.autocrlf` / `CoCreateInstance` の部分一致。`docs/subsystems/office-to-pdf.md` は変換のみ |
| ブラウザ拡張 | 無い | `webextension` → 0 件。Web 側は PWA マニフェストのみ |
| 課金/サブスクリプション画面 | 無い | `billing` 11 件はテスト・コメント・エラーメッセージ中の語。`subscription` 237 件もアカウント残量の説明文脈のみで UI パッケージ無し |
| Linux 向けデスクトップ配布 | 無い（macOS/Windows のみ） | `apps/desktop/package.json` の `package:*` / `upload:*` スクリプトは `mac-arm64`, `mac-x64`, `win-x64` のみ |
| 組み込みコードエディタ（編集 UI） | 無い（プレビューのみ） | `packages/client` にエディタ系パッケージ無し。`ui-sidebar-documentpreview` はレンダラー切替・折返し・再読込のみ |
| Git 専用 UI（コミット/ブランチ操作画面） | 無い | `packages` に git UI パッケージ無し。Git 操作はシェル/ツール経由、`workspace-changes` はターン前後のスナップショット取得のみ（`docs/subsystems/deliverables.md`） |
| 出荷済み TUI プロファイル | 無い | `docs/cli-help.md` の Contents は `dsh`, `dsh plugin`, `acp`, `headless`, `sdk`, `sdk-minimal`, `web` のみ。`dsh tui` は利用例としてのみ記載（`apps/cli/src/args.ts:96-99`） |
