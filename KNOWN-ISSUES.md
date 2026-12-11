# CreateCode KNOWN-ISSUES.md（2026-12-09 更新）

基準ブランチ：`design/f2-review`（`c80c1aa`）。
構成は [`PROJECT-MAP.md`](PROJECT-MAP.md)、引き継ぎは [`docs/createcode-handoff-2026-12.md`](docs/createcode-handoff-2026-12.md)、解消計画は [`docs/createcode-v0.10.0-roadmap.md`](docs/createcode-v0.10.0-roadmap.md)。

## 1. `v0.10.0`（3 OS・OSS リリース）ブロッカー

| 領域 | 項目 | 現状と必要な対処 | 予定フェーズ |
|---|---|---|---|
| **デザイン締切** | F2 スマホ/427 幅スクショ補完と F3 文書整合 | テストデータ不足で一部スクショ未補完。目視確認 → PR マージ → F3 整合 | Phase 0 |
| **信頼境界（重要）** | リポジトリ内 `.createcode/permissions` の事前 allow | clone した外部リポジトリの設定で bash が事前承認されうる。VS Code 型 Workspace Trust（Restricted Mode 起動＋明示的信頼ダイアログ）を実装 | Phase 1 |
| **MCP 認証** | CIMD の公開 URL 既定値が未定 | OAuth 2.1 + PKCE `S256` + RFC 8707 + RFC 7591 動的登録、CIMD（`CREATECODE_MCP_CLIENT_METADATA_URL` 設定時に動的登録より優先）、ローカル MCP 起動前のコマンド全文同意ダイアログは実装済み。OSS 配布用のメタデータ文書の公開先が未定 | Phase 1 |
| **実行可視性・UX** | macOS/Linux の OS サンドボックス未実装。実行制御の実画面確認が未了 | 費用/トークン合計は `/api/v1/usage`、wall-clock timeout・失敗ステップからの再試行・実行中キュー・`Esc` 中断・`Esc×2`/`/rewind` 粒度別復元・初回添付導線は Phase 1 Part 4 で実装。OS サンドボックスは Windows のみ OS 強制（macOS/Linux はコマンドを毎回確認するフォールバック）。`Esc` 中断・キュー・再試行・時間上限の実機確認が残り | Phase 2 |
| **マルチ OS Desktop** | 3 OS 受け入れ（Windows は実機、macOS/Linux は CI の起動・描画スモーク） | KEK 32B 方式と `go-pty` は Phase 2 Part 1、3 OS の外殻（Windows 32px＋Mica、macOS トラフィックライト＋メニューバー、Linux GTK4 Header Bar＋`InvokeSync`＋GPU ポリシー切替）は Part 2 で実装済み。Windows 11 は実機、macOS・Linux（Wayland / X11・Nvidia）は GitHub Actions ランナーでの起動・スクリーンショットスモークで確認する（未署名 macOS の Gatekeeper 初回起動フローはこのジョブの対象外）。下書き保護は Windows DPAPI のみ（macOS 公証・Win 署名は `v0.11.0+` へ分離済み） | Phase 2 |
| **CLI 体験** | 実端末での通し確認 | トークン単位ストリーミング（OpenAI 互換のみ、Anthropic / Gemini ネイティブは一括）、対話 `/rewind` `/tree` `/fork` `/retry` `/timeout`、`ask_user` のピッカー統一は Phase 2 Part 2 で実装済み。実プロバイダー・各 OS の端末での確認が残り | Phase 2 |
| **Web & モバイル** | `serve --web`（デスクトップブラウザは `v0.10.0` 対象）。Tailscale `tsnet`・PWA（iOS/Android）は実験的 | `desktop -browser-dev` が `127.0.0.1` 限定。統合配信は対象。`tsnet` HTTPS/WhoIs/QR、Declarative Web Push、SSE 再接続は `v0.10.0` では実験的位置づけで、未対応・リリース検証なし（Capacitor v9 は `v0.11.0+` へ分離済み） | Phase 3 |
| **OSS 公開衛生** | git 履歴に私的ファイルが残る。初回 Release 未公開 | Phase 4 Part 1 で `LICENSE` の `AGPL-3.0-only` 化、追跡ファイルのサニタイズ、`README.md`/`CONTRIBUTING.md`/`SECURITY.md`/`CHANGELOG.md` 整備、E2E の一時プロファイル強制は完了。残り：`docs/createcode-session-log-2026-10.md` と旧 `work/` スクショが git 履歴（`5b25e9b`・`486dec6` ほか）に残るため公開前に利用者が履歴を整理、二段構成リリース CI（未署名＋SHA-256＋GitHub Attestations）での `v0.10.0` 初回公開（現状 `createcode update` は失敗） | Phase 4 |

## 2. 既知の不具合・残リスク（受容済みを含む）

1. **`NODE_ENV=production` でフロントテストが壊滅する（重大・環境依存）**
   `npm ci` が devDependencies を入れず `tsx` が欠落し、React が `act` を出さず ~229 件の偽失敗が出る。回避：`Remove-Item Env:NODE_ENV` してから `npm ci` / `npm test`。
2. **`VoiceInput` テストの Blob 差異（解消済み）**
   `VoiceInput.test.tsx` が `URL.createObjectURL` を差し替えるため、`npm test` は 797 件全通過（失敗 0）。
3. **`gofmt -l` が CRLF で一部ファイルを偽陽性報告する（軽）**
   CI は Windows で改行正規化するため、改行コードを書き換えて「修正」しない。
4. **旧 E2E（`scripts/ui-e2e/settings-panel.mjs`）が実 `%APPDATA%\createcode\trust\` に書き込む（中）**
   一時 HOME 隔離が未完。Phase 4 の公開衛生で完全隔離する（`desktop/frontend` の新 `npm run e2e` は隔離済み）。
5. **E2E が MCP digest `409` 再承認導線を未検証（中）**
   ユニットテストのみ。UI 側の再承認フローの E2E 追加が必要。
6. **`plugin trust` にクロスプロセスロックが無い（中）**
   `mcp` は `withConfigLock` ありだが `plugin` はプロセス内のみ。Phase 1 で共通ロック化。
7. **digest 計算 → 起動の TOCTOU（中）**
   digest 検証からプロセス起動の間にファイルが差し替わりうる。Phase 1 で対策検討。
8. **plugin digest キャッシュは 256 件超で全消去する簡易上限（軽）**
   無制限成長は解消済み（`internal/plugin/claude.go`）。必要なら LRU へ置換。
9. ~~**外部 source の `enabled` トグル非対応（中）**~~ 解消（Phase 1 Part 2）
   外部 source は利用者側の上書き（信頼ファイルの `disabled`）で無効化できる。定義ファイルは書き換えない。`trusted` と `enabled` の同時変更は 400。
10. **trust 削除が name 単位で source を跨ぐ（軽）** / **plugin 0 件時に破損 trust 警告が出ない（軽）**。
11. **サンドボックスモードの残リスク（中）**
    既定の承認モード `sandbox` は、作業フォルダー内のファイル編集と OS サンドボックス内のコマンドを確認なしで実行する。OS が強制する境界（書き込みはフォルダーと一時領域のみ・ネットワークなし）は Windows AppContainer だけで、macOS / Linux ではコマンドを毎回確認する（画面に明示）。シェルコマンドによるフォルダー内の削除・上書きは、一覧にない書き方（スクリプト経由など）だと確認なしで走り、チェックポイントの巻き戻し対象外。保護パス（`.git` フック・設定、`.createcode`・`.claude`・`.vscode`・`.github/workflows`・`.env` など）への編集ツール呼び出しと破壊系コマンド名は `internal/risk` で常に確認へ回す。サンドボックス内のコマンドが保護パスを書き換えた場合は、実行前の写しから実行後に復元し、追加分は削除する（`internal/tool/bash_sandbox_protect.go`）。AppContainer SID への拒否 ACE はこの開発機で効かなかったため使わない。復元までの実行中は書き換え後の内容が存在する（サンドボックス外の同時 git 操作がそれを読む可能性）。実行中に利用者がエディタで保護パスを編集した場合もその内容は元に戻されるが、上書き前の内容は `.createcode/sandbox-undone/<時刻>/` に残す。サブモジュール（`.git/modules`）は hooks・config・info のみ、`.claude/worktrees` は対象外。保護パスが 2 万件または 64 MB を超えるフォルダーではコマンドを自動実行しない。この開発機ではサンドボックス内からのファイル削除（`del`）が拒否される（本 PR 以前から同じ。ACL 上は許可されているため環境依存の可能性）。
12. **UI タスクセンターの「タスク」および S5 スレッド/マージ状態（中）**
    対応するバックエンド型が未実装（Git 状態は `worktreeStatusItem` の staged / unstaged / untracked / conflict 件数のみ）。

13. **Linux の F10 で主メニューが開かない（軽）**
    Wails beta.30 の GTK4 Header Bar が gtk_menu_button_set_primary を設定しない。主メニューはマウスと各ショートカットで使える。
14. **CLI ストリーム中の再試行で途中の文章が二重に表示される（軽）**
    保存される履歴は 1 回分。
15. **CLI の `/timeout` が質問・承認への回答待ちも数える（軽）**
    回答に時間がかかると、回答直後にターンが時間切れになる。Phase 3 で回答待ちの間は期限を止める。
16. **CLI でストリーム開始後の長いツール実行中に進行表示が出ない（軽）**
    最初の断片でスピナーを止めたままにするため。Phase 3 でツール実行中の表示を戻す。

## 3. 運用上の注意

- **作業ツリー**: 保守者のルートツリーと `.claude/worktrees/` 配下の保持 worktree・ブランチは削除しない。
- **並行作業への配慮**: `internal/run`、`internal/agent`、`internal/tool/fs.go` は並行編集対象になりやすい。他プロセスの `go` / テスト / サーバーを kill しない。
- **検証プロセスの後始末**: テストで起動したサーバー（8090）・`browser-dev`（9147）・Playwright Chromium を必ず終了する。
- **OS パス基準**: trust や設定パスのテストはハードコードせず `os.UserConfigDir()` 起点で書く。
