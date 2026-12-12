# CreateCode — UI 接続契約と未接続（UI）項目

> **Superseded in part (2026-10-31)**: the legacy `ui/` package, the `/ui`
> page and the cookie login are deleted. Any section below that describes
> `ui.*` types, `ui.Handler` mounting or a `/ui` browser view is history only;
> the desktop app in `desktop/` and the bearer-authenticated API are the
> supported surfaces.

このリポジトリは **非UI（CLI/バックエンド）** を実装済み。TUI/デスクトップの画面は方針どおり
**別工程（UI担当: Claude Sonnet 5.5）** で作る。以下は UI が接続するための契約と、未接続項目。

## 1. UI が利用できるバックエンド

- **HTTP API**（`createcode serve`、既定 `127.0.0.1:8090`）:
  - `GET /health` → `{"status":"ok"}`
  - `GET /sessions` → セッション一覧（id/title/cwd/model/updated_at）
  - `GET /session?id=<id>` → 1セッションの export（session + messages）
  - `POST /prompt` body `{sessionID?, cwd?, prompt, mode?}` → `{sessionID, reply}`
    - `mode` 既定 `plan`（read-only）。`build` は `Authorization: Bearer $CREATECODE_TOKEN` 必須。
- **CLI**: `run` `chat` `sessions` `export` `import` `backup` `storage` `usage` `verify` `changes` `revert`
  `diff` `init` `config` `serve` `schedule` `scheduled` `unschedule` `run-due` `doctor` `gh` `fork` `rename`
  `plugins` `search` `reconcile` `orphans` `version` `help`。
- **ツール**: read/write/edit/glob/grep/bash/verify/skill/task/mcp/plugin ＋ 承認（ask/allow）。
- **モード**: build / plan / ask（plan/ask は read/glob/grep/skill のみ）。

UI（TUI 含む）は上記 HTTP API か、`internal/agent` を直接呼び出す形で接続できる。

## 2. UI 未接続（バックエンドは用意済み、画面はこれから）

| 領域 | バックエンド | 状態 |
|---|---|---|
| セッション一覧/詳細 | `/sessions`, `/session`, `sessions` | **API 有り / UI 未接続** |
| チャット送信・ストリーム表示 | `/prompt`（現状は単発応答。SSE/WS は未実装） | **API 有り(単発) / UI 未接続** |
| diff 表示 | `diff`, `changes` | **CLI 有り / UI 未接続** |
| checkpoint/revert | `changes`, `revert` | **CLI 有り / UI 未接続** |
| ファイルツリー/エディタ/シンタックス | glob/read/write ツール | **ツール有り / UI 未接続** |
| 実行ログ/ターミナル | `bash` ツール | **ツール有り / UI(PTY) 未接続** |
| 通知/タスクセンター | schedule テーブル | **store 有り / UI 未接続** |

## 3. ストリーミングについて

`/prompt` は現状 **非ストリーミング**（完了後に本文を返す）。トークン逐次表示が必要なら、UI工程で
provider のストリーミング（SSE）を追加する必要がある（`internal/provider` に `stream:true` 対応を足す）。

## 4. ID105（デスクトップ画面操作 = F8）— 未実装・要独立設計

- 画面キャプチャ／OSマウス・キーボード操作は **実装していない**（OS 呼び出しなし）。
- 台帳（backlog 105/112）自身が「**独立設計レビュー後**」を要求。プライバシー・許可・停止の安全要件を
  先に確定するまで有効化しない。
- バックエンドの足場（ツール登録・承認・境界）は既存の仕組みを流用可能。安全設計の承認後に着手する。
- **安全境界の層（ID112）のみ実装済み**: `ui.ScreenPolicy`（既定 deny、入力は必ず確認、
  app 拒否リスト、pause スイッチ、キャプチャのリダクト領域）。OS 操作は行わず判定のみで、
  ID105 の有効化は独立設計レビュー後まで保留する。

## 5. UI 層の着手（F3, 2026-10-12）

- `ui` パッケージに UI の中核部品を追加した:
  - `ui.Render(string) template.HTML` — サニタイズ済み Markdown レンダラ（raw HTML は
    エスケープ表示、リンクは http/https/mailto/相対のみ許可）。**ID44 Markdownプレビュー**の中核。
  - `ui.Highlight(code, lang) template.HTML` — コードのシンタックスハイライト（Go/Python/
    JS/TS/シェル/SQL/Rust/JSON、未知言語はエスケープのみ）。**ID35 シンタックスハイライト**。
    `Render` のフェンス付きコード（`"```go"` 等）は自動でハイライトされる。
  - `ui.MediaKindOf`/`ui.MediaPreview` — 拡張子で画像/動画/音声/PDF/テキスト/その他を判定し、
    `<img>`/`<video>`/`<audio>`/`<embed>`/リンクを生成（URL は http/https/mailto/相対のみ、
    値はエスケープ）。**ID45 メディアプレビュー**。
  - `ui.SaveLayout`/`ui.LoadLayout` — ウィンドウ/タブ配置を `<root>/.createcode/ui-state.json`
    に永続化（原子的書込、`Validate` で重複 window id・active tab 範囲を検証、欠落は空）。
    **ID135 ウィンドウ・タブ状態の復元**。
  - `ui.BuildPalette`/`Palette.Search`/`Palette.Shortcut` — コマンドパレットのあいまい検索
    （部分列マッチ）とキーバインド解決（重複 name/keys を構築時に拒否）。
    **ID131 キーボードショートカット・コマンドパレット**。
  - `ui.NewHistory`/`Add`/`Up`/`Down`/`SaveHistory`/`LoadHistory` — 端末コマンド履歴
    （上下履歴ナビ、連続重複の圧縮、上限、`<root>/.createcode/history` への保存/復元）。
    **ID49 コマンド履歴**。
  - `ui.Notices`/`RenderNotice` — 通知センター（完了/エラー/承認待ち等の重大度、未読管理、
    `role`/`aria-live` 付きのエスケープ済み HTML、エラー/承認は `alert`）。
    **ID87 完了通知 / ID88 エラー通知 / ID89 承認待ち通知**。
  - `ui.Editor` — テキストバッファの基本操作（`Set`/`Undo`/`Redo`、上限付き）と未保存変更保護
    （`Dirty`/`MarkSaved`/`Revert`/`CanClose`/`UnsavedGuard`）。**ID127 エディターの基本操作・
    未保存変更保護**。
  - `ui.FocusRing`/`AriaHidden`/`AriaLabel`/`SkipLink` — キーボードフォーカス順（Tab/Shift+Tab
    で無効/非表示をスキップしラップ）と ARIA 補助・スキップリンク。**ID110 アクセシビリティ・
    キーボード操作**。
  - `ui.LogStream` — 追記型のリアルタイム実行ログ（上限付きリングバッファ＋購読ファンアウト。
    `Append`/`Entries`/`Subscribe`/`Close`。購読者はブロッキングせず、溢れた分はドロップ）。
    **ID48 リアルタイム実行ログ**。
  - `ui.LineEditor` — 統合ターミナルの入力行（rune バッファ＋カーソル、insert/backspace/delete/
    Home/End/kill、Up/Down 履歴ナビとドラフト復元、`Submit` で履歴へ）。**ID47 統合ターミナル**。
  - `ui.Viewport` — コードエディターのビューポート（行数上限つきのスクロール窓、`ScrollTo`/
    `ScrollBy` のクランプ、行番号ガター＋`Highlight` 済みの `Render`）。**ID34 コードエディター**。
  - `ui.Notices.Filter`/`UnreadList`/`SaveNotices`/`LoadNotices`/`RenderNoticeList` — タスク
    センター/通知履歴（重大度フィルタ・未読一覧・`<root>/.createcode/notifications.json` 永続化・
    一覧描画）。**ID129 タスクセンター・通知履歴**。
  - `ui.ConnManager`/`ConnLabel` — 接続状態（disconnected/connecting/online/offline/reconnecting）
    と指数バックオフ再接続（1s→倍々→30s cap、`Connected` でリセット）。**ID134 接続状態・
    オフライン・再接続UI**。
  - `ui.Diagnostics`/`Redact`/`IsSecretKey` — 診断ログの表示・安全なエクスポート（secret キーは
    `(set)`/`(empty)`、本文中の `Bearer <token>`・`key: value` をマスク）。**ID136 診断ログの
    表示・安全なエクスポート**。
  - `ui.StorageReport`/`HumanBytes` — ストレージ/キャッシュ管理画面（カテゴリ別使用量の集計・
    降順ソート、削除で解放される量、バイトの可読表示）。**ID130 ストレージ・キャッシュ管理画面**。
  - `ui.AuditLog`/`Filter`/`RenderAudit` — 監査・管理画面（kind/session/部分一致クエリでの
    絞り込み、エスケープ済みの表描画、空状態）。**ID104 監査・管理画面**。
  - `ui.BuildTree`/`RenderTree`/`ValidFileName` — ファイル/フォルダ管理画面（相対パスから
    ディレクトリ優先で整列したツリーを構築、絶対/`..` は除外、名前検証、エスケープ済み描画）。
    **ID126 ファイル・フォルダ管理操作**。
  - `ui.ChangeSet`/`RenderChanges` — ローカル変更管理UI（added/modified/deleted/renamed/
    untracked、staged 切替、staged/unstaged 抽出、status 集計、エスケープ済み描画）。
    **ID125 ローカルGit操作・変更管理UI**。
  - `ui.ReviewComments`/`RenderComments` — 差分へのコメント（file:line アンカー、Add 検証、
    file 別の行順一覧、未解決/解決、エスケープ済み描画）。**ID37 差分へのコメント**。
  - `ui.VoiceController`/`VoiceLabel` — 音声指示の push-to-talk 状態機械（idle/recording/
    transcribing/error、最大長で自動停止、transcript/エラー保持、時刻注入で決定的）。
    **ID92 音声指示**（録音/STT の実 I/O は呼び出し側）。
  - `ui.ExtensionRegistry`/`RenderExtensions` — 拡張機能のライフサイクル・信頼管理（fail-closed:
    発見時は未信頼/無効、信頼しないと有効化不可、信頼撤回で自動無効、有効一覧、エスケープ描画）。
    **ID132 拡張機能のライフサイクル・信頼管理**。
  - `ui.AboutInfo`/`CompareVersions`/`RenderAbout` — バージョン情報・更新・リリースノート画面
    （数値バージョン比較、最新判定、更新有無、新しい順の一覧、エスケープ描画）。
    **ID123 アプリ更新・バージョン情報・リリースノート**。
  - `ui.Summary`/`RenderSummary` — 会話要約の編集（手動編集を pin して自動更新を止め、
    `ResumeAuto` で再開。`class="manual"` マーカー付きでエスケープ描画）。
    **ID71 会話要約の編集**。
  - `ui.Handler(*session.Store) http.Handler` — セッション一覧（`/`）と Markdown レンダリング
    済みメッセージ表示（`/session?id=`）の読み取り専用ブラウザ。相対リンクのみで prefix 対応。
- 配線（integrator）: `cmd/createcode/serve.go` の `handler()` に
  `mux.Handle("/ui/", http.StripPrefix("/ui", ui.Handler(s.st)))` を追加すると `serve` から
  `http://127.0.0.1:8090/ui/` で閲覧できる。`main.go` は編集不要。
- まだ未実装: TUI の対話・編集・送信・リアルタイム表示、desktop（F8/105 は独立設計レビュー後）。
