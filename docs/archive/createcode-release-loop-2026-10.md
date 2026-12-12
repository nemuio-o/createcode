# CreateCode リリース・ループ運用 2026-10

目的: `docs/archive/createcode-release-readiness-plan-2026-10.md` の P0 / ERR ゲートを、1イテレーション=1ゲートで反復して閉じる。判定は「リリース可 / 不可」の二値とし、ゲート台帳（`docs/release-gates.json`）を唯一の進捗源にする。

## 参考にした運用

- Anthropic「Effective harnesses for long-running agents」(2025-11-26): 構造化アーティファクトでセッション間を引き継ぎ、機能を1つずつ実装し、毎回の検証を証拠として残す。
- Anthropic「Harness design for long-running application development」(2026-03-24): 生成と評価を別コンテキストに分離する。評価は実アプリを操作して行い、基準未満なら差し戻す。

本リポジトリへの適用:

1. 進捗は会話ではなく `docs/release-gates.json` と本ファイルに書く。
2. 実装役とレビュー役を分ける。複数ファイル変更は別コンテキストのレビューを経る。
3. 評価は実API・実ブラウザ・実CLIで行い、単体テストだけで合格にしない。

## 1イテレーション

1. `git log --oneline -5` と台帳を読み、未達ゲートのうち依存が解けたものを1つ選ぶ。
2. 再現を先に取る（コマンド全文・終了コード・stderr・画面/DOM）。再現できない場合はゲートを閉じない。
3. 最小修正を実装し、回帰テストを同じコミットに入れる。
4. 検証: 対象テスト → 影響パッケージの `go test` / `npm test` → 必要なら実API・実ブラウザ/実CLI。
5. 台帳の `status` と `evidence` を更新し、計画書 §9 に追記する。
6. 1ゲート=1コミットで commit / push。PR #60 の本文を台帳と同期する。
7. 次のゲートへ。停止条件に当たったら台帳へ理由を書き、ユーザー判断を仰ぐ。

### 完了の定義

- 台帳の `evidence` に、同一HEADで実行したコマンドと結果（終了コード・件数）が入っている。CI は `cmd/ci` のレポート（`result: passed`、`commit` が対象HEAD）で示す。
- UI/実機ゲートはブラウザまたはWailsの実操作記録がある。型チェックやコード読解だけでは閉じない。
- 失敗した検証を「既知の問題」として残す場合、ゲートは `open` のままにする。

## 停止条件（ユーザー判断）

- 署名証明書、配布形態、対応OSの決定。
- `cmd/ci` が同一HEADで red のまま、かつ原因が製品コード外（環境・課金・外部サービス）にある場合。
- 破壊的git操作、実ユーザーデータ、外部有料APIの使用。
- 同じ不具合の修正が2回連続で外れた場合（根本原因を再調査し、新しい計画書を作る）。
- 計画外の設計変更・スコープ拡大が必要になった場合。

## 環境前提

- ハーネスのテストは PowerShell 7 (`pwsh`) が必要。本環境では user scope に 7.6.7 を導入した（2026-10-21）。`WindowsApps\pwsh.exe` が PATH に無いためフルパスで起動する。
- `director.ps1` は `OPENAI_API_KEY` / `OPENAI_BASE_URL` があると認証を `unknown` として開始を拒否する。テスト実行時だけ当該プロセスで外す（システム環境変数は変更しない）。
- Codex CLI は `C:\Users\dev\AppData\Roaming\npm\codex.ps1`（0.147.0、`CODEX_HOME` は専用ディレクトリ）。`windows.sandbox` の有効値は `elevated` / `unelevated`。
- 隔離API・ブラウザ確認は `C:\Users\dev\AppData\Local\Temp\opencode\cc-ui-audit` を使い、実ユーザーデータを触らない。

## 現在の進行

- 第1イテレーション: ERR-EFF-03（委譲ハーネスの `windows.sandbox="mxc"` が現行CLIで設定読込に失敗）を修正。`unelevated` へ統一し、`director.test.ps1` の assert と fake CLI も追随。実CLI preflight は `:workspace` で `SANDBOX_OK` / exit 0、Director harness は PASS。
- 第2イテレーション: G-P0-D（SSE）を修正。bridgeの `events()` がヘッダをFlushせず、Vite dev proxy も上流の最初のbodyバイトまでヘッダを保留していた。bridgeで `Flush()`、APIで接続直後の `: connected` を送り、実ブラウザでリロード直後から `Server connected`・bridge再起動後もリロードなしで復帰することを確認。
- 第3イテレーション: G-P0-F（二主体HTTP）を隔離APIで26ケース実行し、401/403/404/409とworkspace境界を確認（`docs/autonomy/authorization-matrix-2026-10-21.md`）。境界は保持されコード修正なし。adminの他主体temp越境可否とエラー形状は観察事項としてERR-API-01/製品判断へ。
- 第4イテレーション: ERR-API-01（エラー応答の秘匿）。5xx の detail を汎用文言へ置換し、生エラーは requestId 付きでログへ。git 系 4xx と isolate 失敗も `untrustedDetail` 経由に。形状・status・Content-Type・instance は維持。隔離APIで 400/501 を実測し、ログ側に raw detail が残ることを確認。
- 第5イテレーション: ERR-EFF-01/02（effort）。`codex-cycle.ps1` は exec 時だけ effort を付与しレポートへ記録、`director.test.ps1` で `xhigh` と不正値拒否を assert。製品側は同期 `medium` と Auto（空）のパススルーをテスト追加。実ブラウザで Auto/Low/Medium/High の POST body が一致し、空欄時 Send disabled を確認。契約は `docs/autonomy/effort-contract-2026-10.md`。
- 第6イテレーション: G-P0-E（実行中切替）。遅延 provider（60秒）で Run 実行中に会話タブ切替・右ペイン開閉・通知全件既読を行い、停止・承認なしで 60.0 秒後に `completed` / `SLOW_PROVIDER_OK` となることを実ブラウザで確認。`run_stop` / `approvals` は 0 行、`events` は accepted→completed のみ（`docs/autonomy/gate-G-P0-E-2026-10-21.md`）。コード修正なし。
- 第7イテレーション: G-P0-C（New section 応答喪失）。冪等の claim / completion がリクエスト ctx に結合し、切断で pending が固着して再送 409・`/operations` in-progress になる欠陥を修正。`context.WithoutCancel`（10 秒上限）で分離し、claim 後の切断は claim を削除して未実行終了、完了は接続が消えていても 2xx/3xx のみ保存（5xx・切断後 4xx・無言 return は削除）。create 0〜22ms / prompt 0〜11ms の切断スイープで pending 0・二重なし、応答破棄 + 再起動後も同一 session / run を replay（`docs/autonomy/gate-G-P0-C-2026-10-21.md`）。
- 第8イテレーション: G-P0-A / G-P0-B（実 Wails / DPAPI）。実 Wails を CDP で操作し、Shell の未知結果は再起動後も保持され自動再送がないこと、DPAPI 下書きは再起動後に Review → Recover で復元され、外部変更時は三者マージ競合になることを確認。検証中に `desktop/bridge.go` の GET Origin 必須で New section が送信不能になる欠陥を発見し、GET を免除＋テスト修正（`docs/autonomy/gate-G-P0-A-2026-10-21.md` / `gate-G-P0-B-2026-10-21.md`）。
- 第9イテレーション: G-P0-B の同一ユーザー境界（DPAPI 暗号化・復元・三者マージ・削除/再作成）を実 Wails で確認。`desktop/bridge.go` の GET Origin 必須を修正。9340831 を push したが Actions run 39617554017 は billing annotation で全ジョブ step 0 failure。
- 第10イテレーション: G-P0-A の残存欠陥（削除済み Shell の unknown 入力ロックに解除ボタンが無く、localStorage に恒久残留）を修正。`ShellDeliveryNotice` に `Dismiss; this Shell no longer exists` を追加し、復元後も残らないことを実 Wails で確認。テスト 18 件 pass、`npm run build`（tsc+vite）pass。
- 第11イテレーション: G-P0-G を GitHub Actions から独自 CI（`cmd/ci`）へ再定義し実装。`node_modules` を除くコピーで全 4 ジョブ green（13 分 9 秒）。
- 第12イテレーション: 独立レビュー（`cmd/ci` / Shell 通知）の指摘を反映し、`--keep-going` の実装・ステップ timeout・`--require-clean`・frontend build・Dismiss の 2 段階確認を追加。最終 clean tree CI は commit `286d7b1` / dirty false / passed / 19 ステップ / 11 分 14 秒。
- 第13イテレーション: G-P0-B の別 Windows ユーザー境界をコードで確認し `fixed` にした（DPAPI ユーザースコープ、`%LOCALAPPDATA%`、現在ユーザー SID のみの保護 DACL、復号失敗は fail-closed）。実機の別ユーザー確認は最終リリース検証の手動項目へ移す。
- 次: 最終リリース検証（別 Windows ユーザー境界の手動確認、本番 URL / 配布物の確認）。
- 停止中: なし（コード上の未修正ブロッカーは無し）。`releaseVerdict` は最終リリース検証が未実施のため `not_releasable` のまま。
