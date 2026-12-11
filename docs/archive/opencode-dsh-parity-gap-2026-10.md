# opencode / dsh / CreateCode 機能差分（2026-10）

## 目的

CreateCode Desktop が opencode・DeepSeek Harness（dsh）に対してどこで劣り、どこで勝っているかを 1 枚で判断できるようにする。ここから「次に埋める差分」を決め、既存の `createcode-mcp-plugin-compat-plan-2026-10.md` に反映する。

## 入力

| 資料 | 内容 | 状態 |
| --- | --- | --- |
| `docs/archive/tmp-opencode-feature-inventory.md` | opencode 公式ドキュメント（英語 34 フォルダ）由来 54 行 | 既存 |
| `docs/archive/tmp-dsh-feature-inventory.md` | dsh `master` @ `687f282e`（0.2.1-rc.2）のコード・docs 由来 97 行 + プラグイン機構詳細 | 本調査で作成 |
| `docs/archive/tmp-createcode-feature-inventory.md` | CreateCode 実装ベース 69 行 + 「明らかに無いもの」17 項目 | 既存 |
| `docs/archive/createcode-teapot-parity-plan-2026-10.md` | teapot issue 158 件との突き合わせ（Phase 1〜3 完了） | 既存 |

本調査で追加確認したコード事実（インベントリ作成後の変更を含む）:

- `internal/tool/mcp.go`: MCP は **単一の `mcp` ツール**（`{server,tool,arguments}` で手動 list/call）のみ。**MCP サーバーのツールはモデルのツール一覧に展開されない**（`mcp.go:16-23`、`:41-67`）。
- frontend にスラッシュコマンド UI・`@` 参照・ファイルツリー・添付アップロードは無い（`attachFiles` はカンマ区切りのパス文字列を `/attachments/render` に送るだけ、`App.tsx:1051-1064`、`:1814-1816`）。
- 手動圧縮の API ルートは無い（`compact` は `config.Compact` の設定値のみ）。圧縮はエージェントループ内の自動実行（`internal/agent/agent.go:497`）。
- LSP / フォーマッタのコードは無い（`gopls`/`goimports`/`format.Source`/`prettier` ヒット 0）。
- `internal/` に `command` パッケージは無い。カスタムコマンド機構は未実装。

## 凡例

- ● 相当機能あり / ◐ 部分実装 / ○ 無し（探索済みまたは機能記述なし） / ? 未確認 / − その製品に概念が無い
- 優先度は **CreateCode が埋めるべき順**。P0 = 次の実装単位、P1 = 次フェーズ、P2 = 余力、– = 非目標

## 差分表

### A. 拡張機構（MCP / スキル / プラグイン）

| 機能 | opencode | dsh | createcode | 差分の要点 | 優先 |
| --- | --- | --- | --- | --- | --- |
| MCP サーバー登録 | ● | ● | ◐ | stdio のみ・`<root>/.createcode/mcp.json` のみ | P0 |
| **MCP ツールのネイティブ公開** | ● | ● | ○ | opencode/dsh/Claude は各ツールをモデルのツール一覧に出す。CreateCode は `mcp` ツールで手動呼び出しのみ | **P0** |
| MCP remote（Streamable HTTP） | ● | ● | ○ | 計画 §1 で対応予定 | P0 |
| MCP legacy SSE | ?（docs に記述なし） | ?（docs は stdio / Streamable HTTP のみ） | ○ | Claude Code の `type:"sse"` 互換のため対応 | P1 |
| MCP OAuth / DCR | ●（自動認証） | ?（docs に記述なし） | ○ | 計画 §5 | P1 |
| MCP 設定ソース互換（Claude/opencode） | − | − | ○ | 計画 §2 | P0 |
| MCP ツール単位の権限 | ●（ワイルドカード） | ◐（承認プリセット） | ◐（全呼び出し approval） | 計画 §3 + P0-4 | P0 |
| エージェント別 MCP 有効化 | ● | ◐ | ○ | 設定は全体のみ | P1 |
| スキル探索 `SKILL.md` | ● | ● | ◐ | `.createcode/skills` と `~/.createcode/skills` の 2 root のみ | P0 |
| スキル探索の外部互換 | ●（`.claude/skills`・`.agents/skills`） | − | ○ | 追加は低コスト | P0 |
| スキル探索の親ディレクトリ遡り | ●（git root まで） | ? | ○ | 同上 | P0 |
| スキル frontmatter 検証・権限 | ●（name/description 制約、allow/ask/deny） | ○ | ◐（name/description のみ簡易パース） | | P1 |
| カスタムコマンド（`.md`） | ●（`.opencode/commands`） | ●（Host commands） | ○ | CreateCode 最大の構造的穴 | **P0** |
| コマンドテンプレート | ●（`$ARGUMENTS`・`!`・`@`・subtask） | ◐ | ○ | | P0 |
| カスタムツール（任意言語 / TS） | ●（`.opencode/tools` の `tool()`） | ●（TS プラグイン） | ◐（`plugins.json` の command/args） | 引数スキーマ無し・JS 実行無し | P2 |
| プラグインのライフサイクル hook | ●（`tool.execute.before` 等） | ●（Cordis 全機能） | ◐（pre/post のシェル文字列） | 計画 §4 の hooks で部分対応 | P1 |
| Claude プラグイン束（`<plugin>:<name>`） | − | − | ○ | 計画 §4 | P1 |
| プラグインマーケット | ◐（ecosystem 一覧） | ●（公式 JSON インデックス） | ○ | 配布・署名は別問題 | P2 |
| 拡張の設定 UI | ● | ● | ○ | API のみ。計画 §6 | P1 |
| Claude hooks 互換 | − | ●（`claude-code-mods`） | ◐ | 計画 §4 | P1 |

### B. エージェント / 権限

| 機能 | opencode | dsh | createcode | 差分の要点 | 優先 |
| --- | --- | --- | --- | --- | --- |
| エージェントモード / プリセット | ● | ● | ●（ask/plan/build/architect） | 同等 | – |
| Plan モード + レビュー UI | ● | ●（右サイドバーで承認） | ◐（モードのみ） | | P2 |
| サブエージェント | ● | ● | ●（task/team/DAG） | 同等以上 | – |
| ワークフロー / Ralph / PTC | − | ● | ○ | dsh 固有 | P2 |
| 権限の細粒度（allow/ask/deny） | ●（入力パターン別・後勝ち） | ●（承認 + プリセット） | ◐（パス glob / コマンドの許可・拒否） | | P0 |
| `external_directory` 制御 | ● | ●（sandbox） | ◐（workspace 制限はあるが設定不可） | | P0 |
| 同一呼び出しループ検出（doom_loop） | ●（3 回） | ? | ○ | | P1 |
| サンドボックス | ○ | ●（read-only / workspace-write / full） | ○（worktree + env のみ） | Windows 前提でコスト大 | P2 |
| モデルによる自動レビュー | − | ●（実験） | ○ | | P2 |
| TODO ツール | ● | ● | ○ | 低コスト | P1 |
| 永続ゴール | − | ● | ○ | | P2 |
| コンテキスト圧縮 | ●（`/compact`） | ●（`/compact` + pruner） | ◐（自動のみ、手動ルート無し） | | P1 |
| セッション自動タイトル | ? | ●（LLM） | ●（プロンプト先頭から規則生成） | LLM 版は未対応 | P2 |
| プロンプト注入 / キュー | − | ● | ● | Phase 3A で実装済 | – |
| ポリシー（`provider.use`） | ●（実験） | − | ○ | | P2 |

### C. ツール / 実行環境

| 機能 | opencode | dsh | createcode | 差分の要点 | 優先 |
| --- | --- | --- | --- | --- | --- |
| Bash / シェル | ● | ● | ● | | – |
| 永続シェル・ターミナル | ● | ●（pwsh/bash + pty） | ●（PTY API + UI） | | – |
| バックグラウンドジョブ | − | ● | ? | 未確認（`parallel`/`team` は別物） | ? |
| ファイル操作 | ● | ● | ●（22 ツール） | | – |
| LSP 連携 | ● | ● | ○ | コーディングエージェントとして差が大きい | P1 |
| 自動フォーマッタ | ● | − | ○ | 書き込み後フックで実装可 | P1 |
| Web 検索 | ● | ● | ○ | | P1 |
| Web 取得 | ● | ●（untrusted 扱い） | ◐（Browser で代替） | | P1 |
| 画像入力 / vision | ? | ●（`read_image`） | ○（カタログの表示フラグのみ） | | P2 |
| 音声入力 | ? | ●（実験 STT） | ●（Voice + 文字起こし API） | 同等 | – |
| ブラウザ自動化 | − | ●（Stagehand） | ●（headless Chrome + プレビュー） | | – |
| SSH リモート | − | ● | ○ | | – |
| Git worktree | − | ● | ● | | – |
| 過去セッション検索ツール | − | ●（実験） | ◐（API 検索のみ） | | P2 |

### D. 会話 UI / 入力

| 機能 | opencode | dsh | createcode | 差分の要点 | 優先 |
| --- | --- | --- | --- | --- | --- |
| `@` ファイル参照 | ● | ● | ○ | | P1 |
| ファイルツリー | ◐ | ● | ○（API のみ） | | P1 |
| 添付（アップロード / ドラッグ） | ● | ● | ◐（パス文字列入力） | Phase 3C は表示側。投入は未対応 | P1 |
| ドキュメントプレビュー | − | ●（MD/コード/PDF/Office） | ◐（Markdown のみ） | | P2 |
| `/` コマンドパレット | ● | ● | ○ | P0-3 と同時 | P0 |
| マルチタブ | − | − | ● | CreateCode 優位 | – |
| 差分レビュー + 行コメント | − | − | ● | CreateCode 優位 | – |
| Plan レビューサイドバー | ● | ● | ○ | | P2 |
| Trajectory 表示 | − | ● | ◐（ActivityStream） | | P2 |
| 音声入力 UI | − | ● | ○（API のみ） | | P2 |

### E. セッション / 永続化

| 機能 | opencode | dsh | createcode | 差分の要点 | 優先 |
| --- | --- | --- | --- | --- | --- |
| セッション一覧 / 検索 | ● | ● | ● | | – |
| フォーク | ●（`--fork`） | ? | ◐（CLI のみ・HTTP 無し） | HTTP 化は小 | P1 |
| 共有リンク | ●（opncd.ai） | ○ | ○ | 自前ホスト前提なら別計画 | – |
| エクスポート / インポート | ● | ●（ログ ZIP） | ●（検証・バックアップ含む） | | – |
| 使用量統計 / ターンアウトライン | − | ● | ◐（usage のみ） | | P2 |
| スケジュール実行 | − | ●（cron） | ● | | – |
| Webhook 通知 | − | ● | ●（Slack 互換） | | – |
| チェックポイント / 巻き戻し | − | − | ● | CreateCode 優位 | – |
| ピン / アーカイブ / ゴミ箱 | ? | − | ● | CreateCode 優位 | – |

### F. プロバイダ / モデル

| 機能 | opencode | dsh | createcode | 差分の要点 | 優先 |
| --- | --- | --- | --- | --- | --- |
| プロバイダ網羅 | ●（75+ / models.dev） | ●（5 系統） | ◐（OpenAI 互換のみ） | Anthropic/Gemini ネイティブが無い | P1 |
| 認証情報の保存 | ●（`auth login`） | ●（credentials ストア） | ◐（環境変数のみ） | | P1 |
| モデル単位オプション / バリアント | ● | ● | ◐ | | P2 |
| 構造化出力 | ●（JSON Schema） | ? | ? | 未確認 | P2 |
| 公式 SDK | ●（TS） | ●（TS/Python） | ○ | | P2 |

### G. 設定 / 外観

| 機能 | opencode | dsh | createcode | 差分の要点 | 優先 |
| --- | --- | --- | --- | --- | --- |
| 設定の階層・形式 | ●（jsonc、多層） | ●（yml patch、優先順位明示） | ◐（フラット key=value） | | P2 |
| 変数展開 | ●（`{env:}` / `{file:}`） | ◐（credentials 参照） | − | MCP 用のみ計画内 | P1 |
| テーマ | ●（JSON トークン） | ●（light/dark/system + 第三者） | ◐（3 モードのみ） | | P2 |
| キーバインド設定 | ● | ● | ○（ハードコード） | | P1 |
| i18n | ◐ | ●（en/zh） | ○（英語 UI） | | – |
| 設定スキーマ / 検証 | ● | ●（JSON Schema ダンプ） | ○ | | P2 |

### H. 外部連携 / 開発者

| 機能 | opencode | dsh | createcode | 差分の要点 | 優先 |
| --- | --- | --- | --- | --- | --- |
| HTTP API | ● | ● | ●（145 ルート） | | – |
| OpenAPI 公開 | ● | ? | ○ | 小コスト | P1 |
| SSE イベント | ● | ● | ● | | – |
| ACP（Agent Client Protocol） | ● | ● | ○ | IDE 連携の入口 | P2 |
| IDE 拡張 | ● | ○ | ○ | | P2 |
| GitHub 連携 | ●（Actions + mention） | ●（webhook レビュー） | ◐（gh CLI + review-prompt API） | mention 起点が無い | P1 |
| GitLab 連携 | ● | − | ○ | | – |
| エンタープライズ / SSO | ● | − | ◐（トークンスコープ + owner guard） | | – |
| テレメトリ | ? | ●（OTel + 匿名 ID） | ○ | プライバシー方針で非採用 | – |
| トレイ / OS 通知 / 自動更新 | − | ● | ○ | リリース運用上は効く | P1 |
| TUI | ● | ○ | ○ | | – |
| モバイル / PWA | ? | ◐（manifest のみ） | ○ | | – |

## 優先度サマリ

### P0（次に実装する単位）

| # | 項目 | 工数感 | 方針 |
| --- | --- | --- | --- |
| P0-1 | **MCP ツールのネイティブ公開** + transport + 設定ソース + trust | M〜L | 既存 MCP 計画に §7 として追加。`mcp__<server>__<tool>` でツール登録し、承認はサーバー/ツール単位に紐付ける。単一 `mcp` メタツールは残す（互換） |
| P0-2 | スキル探索の互換拡張（`.claude/skills`・`.agents/skills`・`.opencode/skills`・親ディレクトリ・プラグイン配下） | S | 既存 `skill.Discover` の root 追加と origin 付与のみ |
| P0-3 | カスタムコマンド + `/` パレット（`.md`、`$ARGUMENTS`、`!`、`@`、frontmatter の agent/model） | M | 新規 `internal/command`。Claude/openCode 双方のディレクトリを読む |
| P0-4 | 権限の細粒度化（allow/ask/deny パターン、`external_directory`、MCP ツール単位） | M | `internal/approval/policy.go` を拡張。MCP の全呼び出し approval をツール別に緩和可能にする |
| P0-5 | 拡張設定 UI（MCP / スキル / コマンド / プラグイン） | M | 既存 API はある。frontend は新規だがトグル中心の最小構成 |

### P1（次フェーズ）

自動フォーマッタ（S） / Web 検索・取得ツール（S） / TODO ツール（S） / `/compact` 手動（S） / fork の HTTP 化（S） / キーバインド設定（S） / OpenAPI 公開（S） / トレイ・OS 通知・自動更新（M） / 添付の実体アップロード（M） / `@` 参照 + ファイルツリー UI（M） / プロバイダ追加 + 認証保存（M） / GitHub Actions mention 連携（M） / セッション統計・ターンアウトライン（S） / LSP（L）

### P2（余力・設計大）

JS プラグインランタイム + マーケット（L） / カスタムツール実行基盤（L） / サンドボックス（L） / 画像入力（M） / LLM 自動タイトル（S） / 構造化出力・SDK 公開（L） / ACP・IDE 拡張（M） / ドキュメントプレビュー（M） / 永続ゴール（M） / 設定スキーマ・多層設定（M） / テーマトークン（M） / 自動レビュー（M） / Plan レビュー UI（M） / Trajectory 表示（M） / 音声入力 UI（S） / ポリシー機構（M）

### 非目標

TUI / モバイル・PWA / Zen・Go などベンダー課金 / エンタープライズ SSO / 公開共有サービス / SSH リモート / GitLab / テレメトリ / i18n（当面は英語のみ）/ プラグインマーケットの署名・課金。

## CreateCode が既に優位な領域（維持する）

- 承認 + チェックポイント + 巻き戻し、非同期承認 API
- サブエージェントのチーム並列・タスク DAG・verify ツール
- 145 ルートの REST API、冪等キー、owner guard、problem+json、Origin/Host 検査
- 差分レビュー + 行コメント（ETag 楽観ロック）
- ピン / アーカイブ / ゴミ箱 / 完全削除 / エクスポート・インポート・整合性検証
- スケジュール + ファイル変更トリガー + Webhook 通知
- マルチタブ UI、Security / Review / Deps ツール

## MCP / プラグイン計画への反映

`docs/archive/createcode-mcp-plugin-compat-plan-2026-10.md` に以下を追加した。

1. §7「MCP ツールのネイティブ公開」: サーバーごとに `tools/list` を起動時（および設定変更時）に取得し、`mcp__<server>__<tool>` としてモデルのツール一覧へ登録。既存の `mcp` メタツールは残す。ツール名の衝突規則、`RequiresApproval` のマッピング（P0-4 と共通）、キャッシュ無効化を規定。
2. §4 のプラグイン component に `commands/` を追加し、P0-3 のコマンド実装と共有する。
3. §4 のスキル探索に `.claude/skills`・`.agents/skills`・`.opencode/skills` と親ディレクトリ遡りを追加（P0-2）。
4. 「手順」の先頭に P0-1 のネイティブ公開を置き、transport 追加後に「HTTP サーバーのツールも同じ経路で登録される」ことを Check に含める。

## Check（この文書自体の再検証）

```powershell
$repo = "C:\src\createcode-autonomy"
# MCP がメタツールのみであること
Select-String -Path "$repo\internal\tool\mcp.go" -Pattern 'Name\(\) string'
# カスタムコマンド機構が無いこと
Get-ChildItem -LiteralPath "$repo\internal" -Directory | Select-Object -ExpandProperty Name
# 手動圧縮ルートが無いこと
Select-String -Path "$repo\cmd\createcode\*.go" -Pattern 'compact' -SimpleMatch
# LSP / フォーマッタが無いこと
Select-String -Path "$repo\internal\*\*.go","$repo\cmd\createcode\*.go" -Pattern 'gopls','goimports','format\.Source','prettier' -SimpleMatch
# frontend にスラッシュコマンド / @参照が無いこと
Select-String -Path "$repo\desktop\frontend\src\App.tsx" -Pattern 'slash','commandPalette','mention'
```

## 未確認事項

- dsh の MCP OAuth 対応（`docs/subsystems/mcp.md` に OAuth の記述を確認できていない）
- CreateCode のバックグラウンドジョブ実行（`parallel`/`team`/`schedule` 以外の常駐ジョブ）の有無
- CreateCode の構造化出力（JSON Schema）対応の有無
- Phase 3C の添付 UI がアップロードまで含むか（コード上はパス文字列入力のみ）
- opencode のセッション自動タイトル（ドキュメント内に明示記述なし）
