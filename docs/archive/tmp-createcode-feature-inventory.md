# createcode 機能インベントリ（実装ベース）

調査対象: `C:\src\createcode-autonomy`（Go サーバ + Wails v3 デスクトップ + React フロントエンド）
調査日: 2026-10-23 / 手法: ルート登録の全数列挙、パッケージ先頭コメント、`Select-String` による全文検索（`rg` は本機に無いため未使用）
状態の定義: 実装 = コードから動作が読み取れる / 部分 = 一部経路・一部層のみ / 無し = 該当コードが無い（探索方法を併記）

## API サーバー

| 機能領域 | 機能 | 状態 | 根拠 |
|---|---|---|---|
| API | REST API v1（計 145 ルート = serve.go 96 + serve_lifecycle.go 30 + serve_monitor.go 19） | 実装 | `cmd/createcode/serve.go:347-545`、`cmd/createcode/serve_lifecycle.go:40-69`、`cmd/createcode/serve_monitor.go:23-41` |
| API | セッション/メッセージ API（一覧・作成・取得・メッセージ取得/編集・使用量・ワークスペース紐付け） | 実装 | `cmd/createcode/serve.go:353`、`:441-445`、`:460` |
| API | SSE イベントストリーム（購読 + 履歴再生） | 実装 | `cmd/createcode/serve.go:491`、`:492` |
| API | Bearer トークン認証 + スコープ（read/write/approve/admin） | 実装 | `cmd/createcode/serve.go:876-905`、`:944`、`:1212` |
| API | ブラウザ UI 配信と cookie ログイン（`/ui`、`/api/v1/ui/login`） | 実装 | `cmd/createcode/serve.go:493-494`、`:888` |
| API | subject 単位のオーナーガード（session/run/schedule/notification） | 実装 | `cmd/createcode/serve.go:441-485`（`sessionOwnerGuard` 等） |
| API | 冪等キー（`/operations/{operation}/{key}`、作成系 POST で必須） | 実装 | `cmd/createcode/serve.go:446`、`internal/run/idem.go` |
| API | problem+json エラー + Origin/Host 検査 | 実装 | `cmd/createcode/serve.go:1099-1135`、`:843-876` |
| API | Git API（status/branches/history/show/stage/action/commit） | 実装 | `cmd/createcode/serve.go:523-529` |
| API | GitHub API（PR/issue/branch/diff/review-prompt/fix-prompt/comments/runs） | 実装 | `cmd/createcode/serve.go:530-538`、`internal/github/github.go:1-10`（gh CLI 経由） |
| API | PTY ターミナル API（作成・入力・入力状態・リサイズ） | 実装 | `cmd/createcode/serve.go:518-522`、`internal/terminal/terminal.go`、`internal/terminal/terminal_windows.go` |
| API | ライブプレビュー / スクリーンショット | 実装 | `cmd/createcode/serve.go:502-503`、`internal/browser/browser.go:1-3`（Chrome/Chromium/Edge をヘッドレス起動） |
| API | ファイルシステム API（`/fs`、`/fs/tree`） | 実装（UI 未使用） | `cmd/createcode/serve.go:516-517`。frontend に `/fs` 参照 0 件 |

## デスクトップアプリ

| 機能領域 | 機能 | 状態 | 根拠 |
|---|---|---|---|
| デスクトップ | Wails v3 の単一ネイティブウィンドウ（1440x940、フレーム無し） | 実装 | `desktop/main.go:14`、`:49`、`:50` |
| デスクトップ | ブラウザ開発モード（loopback 配信 + Host 検査） | 実装 | `desktop/main.go:21-47` |
| デスクトップ | サーバプロキシ（`/api/v1` 限定・loopback 限定・`..`/CRLF 拒否） | 実装 | `desktop/bridge.go:47`、`:59` |
| デスクトップ | 下書きの永続化とクラッシュ復旧 | 実装 | `desktop/draft_store.go`、`desktop/bridge.go:43`、`desktop/frontend/src/features/workspace/draftRecovery.ts` |
| デスクトップ | トレイ常駐 / ネイティブメニュー | 無し | `grep 'tray\|Tray\|Menu\|menu'`（desktop/*.go）0 件 |
| デスクトップ | OS 通知（トースト） / 自動更新 | 無し | `grep 'Notification\|toast\|updater\|AutoUpdate'`（desktop/*.go）0 件。`/api/v1/updates` はリリースノート表示のみ `cmd/createcode/serve_lifecycle.go:426-430` |

## フロントエンド

| 機能領域 | 機能 | 状態 | 根拠 |
|---|---|---|---|
| UI | タブ型シェル（home/session/project/search/settings、ドラッグ並べ替え、グループ化） | 実装 | `desktop/frontend/src/App.tsx:1338`、`desktop/frontend/src/state.ts` |
| UI | 会話ストリーム表示 + Markdown レンダリング | 実装 | `desktop/frontend/src/features/conversation/Conversation.tsx`、`MarkdownMessage.tsx` |
| UI | ツール実行アクティビティの可視化 | 実装 | `desktop/frontend/src/features/conversation/ActivityStream.tsx`（6KB） |
| UI | 承認ドック（保留承認の一覧・承認/拒否） | 実装 | `desktop/frontend/src/features/conversation/ApprovalDock.tsx`、`App.tsx:111`、`:1810` |
| UI | 差分レビュー + 行コメント（ETag 楽観ロック付き） | 実装 | `desktop/frontend/src/features/workspace/DiffReview.tsx:118-166`、`cmd/createcode/serve.go:454-459` |
| UI | Git パネル（状態・ブランチ・履歴・操作） | 実装 | `desktop/frontend/src/features/workspace/GitPanel.tsx:93-141` |
| UI | 統合ターミナル UI | 実装 | `desktop/frontend/src/features/workspace/ShellPanel.tsx:84-456` |
| UI | 検索 UI（スコープ/種別/期間フィルタ、ハイライト） | 実装 | `desktop/frontend/src/features/search/SearchView.tsx`、`SearchHighlight.tsx`、`App.tsx:769-790` |
| UI | 設定画面（モデル・エージェント・セッション・ストレージ） | 実装 | `desktop/frontend/src/features/settings/{ModelsOverview,AgentManagement,SessionManagement,StorageOverview}.tsx` |
| UI | テーマ切替（system/light/dark）とキーボードショートカット（Esc / Ctrl+Cmd+F / Ctrl+Cmd+Shift+F / Ctrl+Cmd+, / Ctrl+Cmd+N） | 実装 | `desktop/frontend/src/App.tsx:228-243`、`:707-736` |
| UI | 添付ファイル | 部分 | パス文字列の指定のみ `App.tsx:149`、`:1053-1060`、`:1815`（`/attachments/render`）。アップロード・ドラッグ投入は無し |
| UI | ニュースパネル | 実装 | `desktop/frontend/src/features/home/NewsPanel.tsx:33`、`cmd/createcode/serve.go:509` |

## エージェント / ツール

| 機能領域 | 機能 | 状態 | 根拠 |
|---|---|---|---|
| エージェント | ツール呼び出しループ | 実装 | `internal/agent/agent.go:103`、`:160` |
| エージェント | 4 モード（ask/plan/build/architect、エイリアス act/code） | 実装 | `internal/agent/mode.go:9-49` |
| エージェント | ビルトインツール 22 種（Read/Write/Edit/Replace/Move/Copy/Refactor/Glob/Grep/Tree/Bash/Verify/Skill/Rules/MCP/Browser/Security/Voice/Deps/Review/Notify） | 実装 | `internal/tool/defaults.go:4-26` |
| エージェント | 読み取り専用ツール集合（ask/plan/architect 用 8 種） | 実装 | `internal/tool/defaults.go:31` |
| エージェント | サブエージェント委譲（`task`）+ チーム並列 + タスク DAG | 実装 | `internal/tool/task.go:17`、`internal/agent/team.go`、`internal/parallel/parallel.go:1`、`internal/taskgraph/taskgraph.go:1` |
| エージェント | コンテキスト圧縮（要約して継続） | 実装 | `internal/agent/agent.go:497` |
| エージェント | 実行中のプロンプト注入（`/api/v1/inject`） | 実装 | `internal/agent/agent.go:378`、`:390`、`cmd/createcode/serve.go:488` |
| エージェント | トークン/ステップ予算 | 実装 | `internal/agent/agent.go:429`、`:440`、`internal/config/config.go:76-90` |
| エージェント | 承認ポリシー（ツール許可/拒否、パス glob 拒否、コマンド許可/拒否） | 実装 | `internal/approval/policy.go:9-63` |
| エージェント | 非同期承認（HTTP 経由で保留・決定） | 実装 | `internal/approval/async.go`、`internal/session/approvals.go`、`cmd/createcode/serve.go:543-545` |
| エージェント | ファイルチェックポイントと巻き戻し | 実装 | `internal/checkpoint/checkpoint.go:1-14`、`cmd/createcode/serve.go:455-456` |
| エージェント | verify ツール（設定済み検証コマンドのみ実行） | 実装 | `internal/tool/verify.go:12-14` |

## プロバイダ

| 機能領域 | 機能 | 状態 | 根拠 |
|---|---|---|---|
| プロバイダ | OpenAI 互換クライアント（`POST {baseURL}/chat/completions`、reasoning_effort 対応） | 実装 | `internal/provider/openai.go:1-2`、`:58-65` |
| プロバイダ | SSE ストリーミング（content 差分 + usage チャンク） | 実装 | `internal/provider/stream.go:20-45` |
| プロバイダ | モデルカタログ + ライブ `/models` 反映 | 実装 | `internal/model/catalog.go:1-60`、`cmd/createcode/serve.go:505-506` |
| プロバイダ | Anthropic / Gemini / Bedrock 等のネイティブ実装 | 無し | `internal/provider` は `openai.go` と `stream.go` の 2 ファイルのみ |
| プロバイダ | 音声書き起こし（`/audio/transcriptions`） | 実装 | `internal/voice/voice.go:1-3`、`cmd/createcode/serve_lifecycle.go:62` |

## 設定

| 機能領域 | 機能 | 状態 | 根拠 |
|---|---|---|---|
| 設定 | 設定ファイル（`~/.createcode/config`、`<dir>/.createcode/config`、`profile.<name>.*`）。形式はフラットな `key=value` のみで YAML/TOML 非対応 | 実装 | `internal/config/config.go:57-98`、`:183-192`、`:380-393` |
| 設定 | 環境変数オーバーライド（CREATECODE_*） | 実装 | `internal/config/config.go:65-116` |
| 設定 | API キーは環境変数のみ（ファイル保存・キーチェーン無し） | 実装 | `internal/config/config.go:107`、`:177`、`:394-421`（secretConfigKeys） |
| 設定 | AGENTS.md / `.createcode/AGENTS.md` / `.createcode/memory.md` のシステムプロンプト注入 | 実装 | `cmd/createcode/main.go:3736-3749` |
| 設定 | パス glob 別の追加ルール（`.createcode/rules.json`） | 実装 | `internal/rules/rules.go:15-50` |

## 拡張機構

| 機能領域 | 機能 | 状態 | 根拠 |
|---|---|---|---|
| 拡張 | MCP クライアント（stdio JSON-RPC、`trusted` 明示が無いと起動しない） | 実装 | `internal/mcp/mcp.go:1-60` |
| 拡張 | コマンド型プラグインツール（`.createcode/plugins.json`） | 実装 | `internal/plugin/plugin.go:1-31` |
| 拡張 | スキル（`<root>/*/SKILL.md` の探索 + `skill` ツール） | 実装 | `internal/skill/skill.go:17-40`、`internal/tool/defaults.go:4` |
| 拡張 | ツール前後フック（`.createcode/hooks.json`） | 実装 | `internal/hooks/hooks.go:1-2` |
| 拡張 | ファイルベースのエージェント定義（YAML front matter + 本文） | 実装 | `internal/agentdef/agentdef.go:1-30` |
| 拡張 | ワークフロー（名前付きシェル手順の保存・再実行） | 実装 | `internal/workflow/workflow.go:1-2`、`cmd/createcode/serve_lifecycle.go:638-780` |
| 拡張 | 拡張マーケットプレイス / 配布 | 無し | `/api/v1/extensions` は plugins.json の一覧を返すだけ `cmd/createcode/serve_lifecycle.go:786` |

## セッション / 永続化

| 機能領域 | 機能 | 状態 | 根拠 |
|---|---|---|---|
| セッション | SQLite 永続化（sessions/messages/checkpoints/approvals/usage） | 実装 | `internal/session/store.go:99`、`:330`、`:442`、`:864` |
| セッション | ピン留め / アーカイブ / ゴミ箱 / 完全削除 / 期限パージ | 実装 | `internal/session/store.go:761-772`、`:1032-1066`、`:1080`、`cmd/createcode/serve_monitor.go:41` |
| セッション | エクスポート / インポート / バックアップ / 復元 / 整合性検証 | 実装 | `internal/session/export.go:46`、`:245`、`:411`、`cmd/createcode/serve.go:449-452`、`cmd/createcode/serve_lifecycle.go:964` |
| セッション | 全文検索（独自 `search_documents` 索引 + トリガー同期。FTS5 ではない） | 実装 | `internal/session/search_index.go:44-58`、`internal/session/search_query.go` |
| セッション | フォーク（Export→Import） | 部分 | CLI のみ `cmd/createcode/main.go:3203-3240`。HTTP ルートは無い |
| セッション | セッション検証 / 照合 / ワークスペース紐付け | 実装 | `cmd/createcode/serve.go:445`、`:453`、`:483` |
| セッション | トークン使用量の記録・集計 | 実装 | `internal/session/store.go:330-344`、`cmd/createcode/serve.go:444`、`cmd/createcode/serve_lifecycle.go:42` |
| セッション | スケジュール実行（一回限りのプロンプト）/ ファイル変更トリガー | 実装 | `internal/schedule/schedule.go:1`、`internal/trigger/trigger.go:1-2`、`cmd/createcode/serve_monitor.go:27-30` |
| セッション | Webhook 通知（Slack 互換 JSON） | 実装 | `internal/notify/notify.go:1-3` |

## 明らかに無いもの

| 機能 | 探索方法（ヒット 0 件） |
|---|---|
| LSP / 診断フィードバック | `grep 'gopls\|LSP\|language ?server\|textDocument/'`（*.go 全体） |
| 自動フォーマッタ統合 | `grep 'gofmt\|prettier\|formatter'` → テスト内の文字列のみ。書込み後フック無し |
| サンドボックス実行（bwrap/firejail/コンテナ） | `grep 'bubblewrap\|firejail\|sandbox-exec\|seccomp\|docker run'`。隔離は worktree+env のみ `cmd/createcode/main.go:1957-1959` |
| WebSocket | `grep 'websocket\|Upgrader'`（SSE + POST のみ） |
| OpenAPI / gRPC / SDK 生成 | `grep 'openapi\|swagger\|\.proto\|grpc'` |
| ACP / IDE 連携プロトコル | `grep 'ACP\|agent-client-protocol\|acp-go'` |
| 共有リンク（公開 URL 化） | `grep 'share ?link\|shareLink\|public link'` |
| OS キーチェーン / 資格情報ストア | `grep 'keyring\|wincred\|keychain\|Credential ?Manager'` |
| トレイ・ネイティブメニュー・OS 通知・自動更新 | `grep 'tray\|Menu\|Notification\|updater'`（desktop/*.go） |
| マルチウィンドウ | `application.New` 直下のウィンドウ生成は 1 箇所 `desktop/main.go:50` |
| クライアント単位レート制限・`/metrics` | ルート列挙と grep で該当なし（run の同時実行制限のみ `internal/run/limit.go`） |
| 仮想スクロール | `grep 'virtualiz\|overscan\|IntersectionObserver'`（frontend 全体） |
| 画像/vision 入力 | `internal/provider/openai.go` の Message は content 文字列のみ。vision はカタログの表示フラグ `internal/model/catalog.go:38` だけ |
| 音声入力 UI・ファイルツリー/エディタ UI | frontend に `voice`・`/fs` 参照 0 件（API 側のみ存在） |
| MCP の HTTP/SSE トランスポート | `internal/mcp/mcp.go` は `exec.Command` + stdio 専用 |
| クリップボード連携 | `grep 'clipboard\|Clipboard'`（*.go, frontend） |
