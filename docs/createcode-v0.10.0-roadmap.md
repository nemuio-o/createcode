# CreateCode `v0.10.0`（ver.0.10.00）3 OS 展開＆OSS リリースロードマップ（Android/iOS は `v0.11.0+`・実験的）

- **作成日**: 2026-12-09（事前決定事項を確定反映済み）
- **基準リポジトリ**: `design/f2-review`（`c80c1aa` 時点）
- **目標マイルストーン**: **Windows / macOS / Linux（3 デスクトップ OS）で既製品（Cursor / Claude Code / Codex / Zed / Linear）以上の UX を備えた OSS 初回リリース**。Android / iPhone（iOS）は `v0.10.0` の対象外とし、モバイル関連コード（`serve --web` ペアリング・Tailscale `tsnet`・PWA・Web Push）は実験的（未対応・リリース検証なし・実機受け入れなし）として残す。正式なモバイル対応（PWA 堅牢化・Capacitor ネイティブシェル）は `v0.11.0` 以降。
- **バージョン表記の注記**: 目標の `ver.0.10.00` は、SemVer 2.0.0（先頭ゼロ禁止）に準拠し、Git タグ・配布物・API では **`v0.10.0`** を正式表記とする。

## 確定済みの事前決定事項（2026-12-09 ユーザー決定）

Opus 5.5 は以下の 3 点を前提として進め、再確認を求めないこと。

1. **対応 OS ライン**: `v0.10.0` は **Windows / macOS / Linux の 3 デスクトップ OS**（デスクトップアプリ・CLI・`createcode serve --web` のデスクトップブラウザ UI）を完成範囲とする。Android / iPhone（iOS）は `v0.10.0` の対象外。モバイル関連コード（`serve --web` ペアリング・Tailscale `tsnet`・PWA・Web Push）は実験的として残すが、未対応・リリース検証なし・実機受け入れなし。**正式なモバイル対応（PWA 堅牢化・Capacitor v9 薄膜ネイティブシェル：ロック画面承認ボタン・Taptic Engine）は `v0.11.0` 以降**へ分離する（2026-12-11 決定）。
2. **OSS ライセンス**: **`AGPL-3.0`** を採用する（改変版のネットワーク提供にもソース開示を義務付け）。
3. **コード署名・公証**: `v0.10.0` は **未署名バイナリ＋SHA-256 チェックサム＋GitHub Attestations（`actions/attest@v4`）** で公開し、macOS 公証（Notarization）・Windows コード署名は後日導入する（README・リリースノートに Gatekeeper / SmartScreen の検証・回避手順を明記）。

---

## 1. 「既製品レベル以上」の定義（3 デスクトップ OS 共通の受け入れ基準）

| 軸 | CreateCode `v0.10.0` の基準 | 根拠（一次資料） |
|---|---|---|
| **応答速度** | UI 直接操作（切替・入力・差分展開）は **100ms 未満**（目標 50ms）。**400ms 未満の処理にスピナーを出さない**。トークン/差分ストリーム中もメインスレッドをブロックしない | NN/g 知覚限界、Doherty Threshold、Linear 50ms 基準、Zed 非同期描画 |
| **承認疲労の解消** | OS サンドボックスをデフォルト有効化し、ワークスペース内作業の許可プロンプトを大幅削減。高リスク（外部送信・破壊操作・境界外）のみ「契約型承認ゲート（判断の欄）」で止める | Anthropic 実測（93% 盲目承認・サンドボックスで 84% 削減）、Zed Sandboxing、Shape of AI |
| **制御と復元** | 実行中でもグレー表示のキューへ追加入力可能。`Esc` 単押しで作業保持のまま中断、`Esc×2` / `/rewind` で「コードのみ / 会話のみ / 両方」の粒度復元。並列タスクは Git worktree 隔離 | Claude Code Interactive Mode / Checkpoints、OpenAI Codex App |
| **レビューと誠実さ** | 差分は省略せず展開＋行単位インラインコメント。計画・実行・根拠を 3 分離。取得不能な値（費用・結果不明）は 0 と書かず「取得できません」と明示。擬人化・迎合文言を排する | Zed Delta、Shape of AI、NN/g Error Checking |
| **OS ネイティブ適合** | 3 デスクトップ OS でクローム・メニュー・修飾キーを各 HIG に分離。iPhone / Android は `v0.10.0` では実験的（PWA で通知タップ即承認・仮想キーボード追従・スリープ復帰同期は `v0.11.0+` の正式対応） | Apple HIG、Fluent 2、GNOME HIG、WebKit Declarative Web Push |
| **信頼境界（OSS 安全）** | 未信頼リポジトリは Restricted Mode 起動（`.createcode/permissions` の自動許可を無視）。MCP は `2026-07-28` 仕様（OAuth 2.1 + PKCE `S256` + CIMD、ローカル起動前コマンド全文同意） | VS Code Workspace Trust、MCP 2026-07-28 仕様、OpenSSF OSPS Baseline |

---

## 2. 3 OS アーキテクチャ方針（＋実験的モバイル）

| 対象 OS | `v0.10.0` 採用構成 | 必須要件・ハマりどころ |
|---|---|---|
| **Windows** | Wails v3.1.0+ GA + React 19（WebView2）＋ Go サーバー | 32px タイトルバー・Mica・`Ctrl` 基準。DPAPI/`wincred` は 2,560 バイト上限があるため **32 バイトマスター鍵（KEK）のみ保存＋ローカル AES-GCM**。PTY は `aymanbagabas/go-pty`（ConPTY）。未署名 ZIP/NSIS＋SHA-256＋Attestations |
| **macOS** | Wails v3.1.0+ GA（WKWebView）＋ Go サーバー | トラフィックライト・グローバルメニューバー・`Cmd` 基準。**`zalando/go-keyring` は `/usr/bin/security` 呼び出しの UX/ACL 欠陥があるため不可、`keybase/go-keychain` を採用**。`v0.10.0` は未署名 `.app`/アーカイブ＋SHA-256＋Attestations（Gatekeeper 初回起動手順を明記） |
| **Linux** | Wails v3.1.0+ GA（GTK4 + WebKitGTK 6.0）＋ Go サーバー | GTK4 Header Bar（`LinuxMenuStylePrimaryMenu`）・`Ctrl` 基準。**`(*Menu).Update()` は必ず `application.InvokeSync` で包む（GTK4 SIGSEGV 回避）**。Nvidia 白画面対策に `WebviewGpuPolicyNever` 切替を提供。Secret Service＋デーモン不在時暗号化ファイルフォールバック。AppImage（`linuxdeploy`）＋`.deb`/`.rpm` |
| **Android & iPhone（`v0.10.0` 対象外・実験的）** | `v0.10.0` は未対応・リリース検証なし・実機受け入れなし。コード（`createcode serve --web` ＋ Tailscale `tsnet` v1.106.4+ ＋ PWA）は実験的として残し、正式対応は `v0.11.0+` | 将来構成：`tsnet.ListenTLS` による自動 HTTPS + `WhoIs` パスワードレス認証 + ターミナル QR ペアリング。iOS 18.4+ Declarative Web Push（`navigate` ディープリンク）、`visibilitychange` + `Last-Event-ID` SSE + 復帰時スナップショット並列取得、`visualViewport` 仮想キーボード補正、`safe-area-inset`（`v0.11.0+` で Capacitor v9 を追加予定）。これらは `v0.10.0` のリリースゲートに含めない |

---

## 3. `v0.10.0` までの 5 フェーズ（Phase 0〜4）＋ `v0.11.0+` 予定

```mermaid
flowchart LR
  P0["Phase 0: F2/F3 完了<br/>デザイン改修締切"] --> P1["Phase 1: コア UX &<br/>信頼境界基盤"]
  P1 --> P2["Phase 2: Desktop 3 OS<br/>Win / Mac / Linux + CLI"]
  P1 --> P3["Phase 3: Web 統合配信<br/>デスクトップブラウザ（モバイルは実験的）"]
  P2 --> P4["Phase 4: AGPL-3.0・衛生・<br/>CI 配布 → v0.10.0 公開"]
  P3 --> P4
  P4 -. "v0.11.0+" .-> P5["Capacitor v9 ネイティブ &<br/>macOS/Win コード署名"]
```

### Phase 0: デザイン全面改修の締切（現在地・自律実行範囲）
- **目的**: `design/f2-review` の未完作業を閉じ、以降の UI 正本を確定する。
- **タスク**:
  1. F2 欠落スクショ（スマホ/427 幅・テストデータ投入）の補完と画面目視確認 → F2 PR マージ。
  2. F3：`DESIGN.md` / `PRODUCT.md` と実装の最終整合（H8 Home 完了反映・既知違反リストの棚卸し）。
- **完了ゲート**: 単体テスト・`npm run check:design`・Playwright e2e（8 窓 × 5 場面 + axe）全通過、`master` マージ完了。

### Phase 1: 既製品超えコア UX ＆ セキュリティ信頼境界
- **タスク**:
  1. **承認疲労の解消**: OS サンドボックス実行のデフォルト化（境界内編集・許可通信の自動許可）、2 段階リスク分類、契約型/助言型計画の分離。
  2. **割り込み・復元・速度**: 実行中キュー投入、`Esc` 単押し中断、`Esc×2` / `/rewind` 粒度別復元（コードのみ/会話のみ/両方）、新規会話の初回添付導線、400ms 未満スピナー禁止とストリーム描画の非ブロック化。
  3. **実行可視性 API**: 費用・トークン合計 API、wall-clock timeout 設定、失敗ステップからの再試行可否 API を実装し UI へ接続。
  4. **Workspace Trust（VS Code モデル）**: 未信頼リポジトリは Restricted Mode 起動とし、`.createcode/permissions` の事前 allow を明示的 Trust 付与まで完全無効化。親フォルダ単位の信頼継承を実装。
  5. **Plugin / MCP 堅牢化**: `plugin trust` のクロスプロセスロック・TOCTOU 対策・digest キャッシュの LRU 化（256 件超全消去の簡易上限は実装済み）・外部 source の `enabled` トグル。MCP `2026-07-28` 準拠（OAuth 2.1 + PKCE `S256` + RFC 8707 + RFC 7591 は実装済み。残りは CIMD とローカル MCP 起動前のコマンド全文同意ダイアログ）。
- **完了ゲート**: Workspace Trust / MCP / Plugin のセキュリティ回帰テスト全通過、主要 UI 操作 `< 100ms`。

### Phase 2: Desktop 3 OS ネイティブ完成（Windows / macOS / Linux）＋ CLI 磨き込み
- **タスク**:
  1. **資格情報ストア刷新**: 32 バイトマスター鍵（KEK）＋ローカル AES-GCM 構造へ統一（macOS `keybase/go-keychain`、Windows DPAPI/`wincred`、Linux Secret Service＋暗号化ファイルフォールバック）。
  2. **クロスプラットフォーム PTY**: `aymanbagabas/go-pty` へ統一し、Windows ConPTY・macOS/Linux Unix PTY を共通化。
  3. **3 OS ネイティブ UX**: macOS（グローバルメニューバー・トラフィックライト・`Cmd`）、Windows 11（32px タイトルバー・Mica・`Ctrl`・実機 Wails/DPAPI 受け入れ）、Linux（GTK4 Header Bar・`(*Menu).Update()` の `InvokeSync`・Nvidia GPU ポリシー切替・Wayland/X11 確認は CI スモーク）。
  4. **CLI 磨き込み**: トークン単位ストリーミング表示、対話 CLI 内 `/rewind` `/tree` `/fork`、C2 選択式質問の TUI 統一。
- **完了ゲート**: Windows 11 は実機で起動・接続・承認・端末・下書き・終了まで通し検証 PASS。macOS（arm64 / Intel）と Linux（X11）は GitHub Actions ランナーの起動スモーク（`release-desktop.yml` の `smoke` ジョブ: 配布物の起動・ローカル `createcode serve` への接続・ウィンドウ描画のスクリーンショット）PASS。macOS / Linux の承認・端末・下書きの操作確認、Wayland、未署名 macOS の Gatekeeper 初回起動フローはこのゲートの対象外。

### Phase 3: Web 統合配信（デスクトップブラウザ）＆ 実験的モバイル（Tailscale `tsnet` + PWA for Android / iPhone は `v0.11.0+` 正式対応）
- **タスク**:
  1. **`createcode serve --web` 統合配信**: `internal/server` から `frontend/dist` を直接配信し、`desktop -browser-dev` 依存を解消。ループバック外での Bearer / Cookie + CSRF 認証、OS 非依存ファイルアップロード。
  2. **Tailscale `tsnet` 埋め込み（実験的・`v0.10.0` リリースゲート外）**: `tailscale.com/tsnet`（v1.106.4+）による `ListenTLS` 自動 HTTPS + `WhoIs` パスワードレス認証 + ターミナル QR ペアリング（`?pair=<one-time-token>`）。CT ログ公開を踏まえホスト名に機密名を含めない注意表示。
  3. **PWA ＆ モバイル通信堅牢化（実験的・`v0.10.0` リリースゲート外）**: `manifest.json`（`display: standalone`）・アイコン・`viewport-fit=cover`・`env(safe-area-inset-*)`。iOS 18.4+ Declarative Web Push（`Urgency: high`・`Topic`・`navigate` ディープリンク）。`visibilitychange` 時の SSE 再接続（`Last-Event-ID`）＋`GET /api/v1/approvals?status=pending` スナップショット並列同期。
  4. **モバイル承認 UX（実験的・`v0.10.0` リリースゲート外）**: `visualViewport` 仮想キーボード補正、親指ゾーン承認バー、承認 API 冪等化、破壊的操作の 2 段階/スワイプ確認、`MediaRecorder`（`isTypeSupported` 判別）音声入力、ホーム画面追加のガイド UI。
- **完了ゲート（`v0.10.0`）**: `createcode serve --web` のデスクトップブラウザ UI で、統合配信 → ログイン（セッション Cookie + CSRF）→ 承認 → ファイルアップロード → 再接続まで通ることを確認。モバイル実機ゲート（iPhone（iOS 18.4+ Safari PWA）／Android（Chrome PWA）で QR ペアリング → スリープ復帰再同期 → 通知タップ → 承認完了まで 1 分以内）は `v0.11.0+` へ移す。

### Phase 4: OSS 公開衛生（AGPL-3.0）・マルチ OS 自動配布・`v0.10.0` リリース
- **タスク**:
  1. **ライセンス・衛生**: `LICENSE` を **`AGPL-3.0`** へ差し替え（および README 表記更新）。全ドキュメント・テストデータから個人パス（`C:\src\...`）・私的プロジェクト名（`Gradebook`, `StudyPlanner` 等）を除去。E2E テストの実 `%APPDATA%` 書き込みを完全隔離。`docs/` の旧作業ログを `docs/archive/` へ整理。
  2. **OpenSSF OSPS Baseline（2026-08-28）準拠**: 英語ファースト `README.md`（未署名バイナリの検証・初回起動手順を含む）、`CONTRIBUTING.md`、`SECURITY.md`（14 日以内初期応答＋GitHub Private Vulnerability Reporting）、`CHANGELOG.md`（`0.x` 破壊的変更ポリシー明記）。
  3. **二段構成リリース CI（未署名＋SHA-256＋GitHub Attestations）**:
     - **CLI（GoReleaser OSS）**: GitHub Releases + `checksums.txt` + `actions/attest@v4`（GitHub Attestations）+ `homebrew_casks`（独自 Tap）+ `scoop` + `winget` + `nfpm`（`.deb`/`.rpm`）。
     - **Desktop GUI（OS ネイティブ CI）**: Windows（NSIS/ZIP）、macOS（`.app`/アーカイブ）、Linux（`linuxdeploy` AppImage）をビルドし、全成果物に SHA-256 と GitHub Attestations を付与。
  4. **最終品質磨き（Quality Pass）**: 3 デスクトップ OS すべてで「バグではない微小な違和感」（ボタン高さ不揃い、改行ガタつき、フォーカス飛び、翻訳漏れ）を潰す。
- **完了ゲート**: Windows は実機、macOS / Linux は GitHub Actions ランナーの起動・スクリーンショットスモークジョブで動作確認（未署名 macOS の Gatekeeper 初回起動フローはこのジョブの対象外）。`createcode update` 実動作・OpenSSF 必須項目確認完了 → **`v0.10.0` タグ公開**。

### `v0.11.0+` 以降（今回のスコープ外・ロードマップ上の次手）
- **正式なモバイル対応（Android / iPhone（iOS））**: `v0.10.0` で実験的に残したモバイル関連コードを正式サポートへ引き上げる。PWA 堅牢化（インストール・通知タップ即承認・仮想キーボード追従・スリープ復帰同期）、Tailscale `tsnet`（`ListenTLS` + `WhoIs` + QR ペアリング）、Declarative Web Push、SSE 再接続をリリースゲート化し、iPhone（iOS 18.4+ Safari PWA）／Android（Chrome PWA）実機で QR ペアリング → スリープ復帰再同期 → 通知タップ → 承認完了まで 1 分以内の受け入れを通す。
- **Capacitor v9 薄膜ネイティブシェル**（iOS ロック画面承認ボタン・Taptic Engine・TestFlight / Google Play 配布）
- **macOS Notarization（Developer ID 公証）＆ Windows コード署名**（SignPath 等 OSS 向け署名も検討）

---

## 4. 役割分担（トークン効率と品質の両立）

| フェーズ | Claude Opus 5.5（設計判断・UI/UX・レビュー・境界検証） | cmdc DeepSeek（非デザイン実装・テスト・反復作業） |
|---|---|---|
| **Phase 0** | F2 画面目視・最終判断・PR マージ（段 7 まで自律） | 欠落スクショ補完・テストデータ投入・文書整合下書き |
| **Phase 1** | Workspace Trust / サンドボックス / MCP 信頼境界レビュー | API 実装（費用・timeout・再試行）・trust ロック・単体/結合テスト |
| **Phase 2** | 3 OS ネイティブ UX 比較レビュー・実機確認項目判定 | `SecretStore`（KEK + OS 実装）・`go-pty` 移行・CLI ストリーミング実装 |
| **Phase 3** | `serve --web` のデスクトップブラウザ受け入れ（モバイル承認 UX・QR ペアリング動線設計・実機確認は `v0.11.0+`） | `serve --web` 統合・`tsnet` 配線（実験的）・Service Worker / SSE 再接続テスト |
| **Phase 4** | セキュリティ公開監査・英語 README / AGPL-3.0 / SECURITY.md 仕上げ | 個人情報サニタイズ検索・E2E 隔離・GoReleaser / Attestations CI 構築 |
