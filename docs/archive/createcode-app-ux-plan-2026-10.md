# CreateCode モック UX 向上 計画書（2026-10）

## 目的
`docs/archive/createcode-app-mock-2026-10.html`（下書き）を、実アプリ実装の参照に耐える高忠実度・操作可能モックへ引き上げる。デザイン品質のため Sonnet（`claude-sonnet-5-5`）を編集担当とし、視覚・操作/状態・画面追加・会話体験・フローの5領域を段階的に改善する。

## 変更対象
- 編集（Sonnet）: `docs/archive/createcode-app-mock-2026-10.html` のみ
- 変更しない: `createcode-app-design-2026-10.md`（設計書）, `createcode-trace-136.csv`, 既存計画書群, 差分レポート
- 新規: 本計画書、ステップ別プロンプト（temp）

## 前提・制約
- 成果物は単一の静的 HTML（CSS/JS 同梱）。外部 CDN・新規ライブラリ禁止。Tailwind 禁止。
- 色は既存トークン `--cc-*`（`--cc-static-*` / `--cc-alias-*`）を使用し、**CSS に直値色を書かない**（新色はトークン追加→参照）。
- 字階は `--cc-fs-*`（hero28/display20/content13.5/ui12/ui-2 11/code12）。余白は `--cc-s-*`。角丸は `--cc-r-*`＋`corner-shape: superellipse(1.5)`。罫線は 0.5px hairline（l1–l4）。
- WCAG AA 維持（本文 4.5:1、UI 3:1）。既存合格値を悪化させない。
- UI 文言は英語。絵文字禁止。
- 既存の検索 S22（`.search-*`, `#searchView`, `openSearch`/`closeSearch`, `Ctrl+Shift+F`/`Ctrl+F`/`F3`/`Shift+F3`）と既存 id を壊さない。id 重複禁止。

## 手順（各ステップ＝新規セッション＝1プロンプト。同一セッション再投入禁止）
1. **Step1 視覚の作り込み**: 余白・整列・リズム、字階/行間/ウェイト、陰影・境界・hover/選択トーン、アイコン/バッジ/チップ/ボタンの寸法、ヘアライン一貫性。下書き感の除去（構造・機能は変えない）。
2. **Step2 操作・状態**: hover/focus-visible/active/disabled、loading/empty/error 状態、遷移の途中状態、キーボード操作、トースト/通知。
3. **Step3 画面の追加・拡充**: 未モックのサーフェス可視化（設計書 §3 準拠: S5 Changes / S6 Files・Editor / S9 Task Center / S16 Git など）。
4. **Step4 会話体験＋フロー**: トーク領域・Composer・承認/差分フロー、左サイドバー検索ボックスの入力で即検索（Enter 不要）等のフロー改善。
- 1ステップが1プロンプトに収まらない場合は分割し、その分割も新規セッションで行う。

## Check 方法（各ステップ共通・メイン担当）
- Playwright で実ブラウザ表示（`http://127.0.0.1:8765/createcode-app-mock-2026-10.html`）。
- console errors/warnings = 0（favicon 404 を除く）。
- レイアウト: 1024/1280/1440 × 高さ 560/760/900 の9組合せで横スクロール 0。
- CSS 直値色なし（装飾用途の許可リスト外に `#hex`/`rgb(`/`rgba(` の直書きが無い）。
- id 重複なし。`.search-*` 等の既存クラス維持。
- WCAG コントラスト実測（主要テキスト・状態色）AA 維持。
- 主要操作: サイドバー検索入力→即結果、`Ctrl+F`/`Ctrl+Shift+F`、`Esc`、`F3`/`Shift+F3`、タブ切替、折畳。
- スクショ保存（`docs/cc-mock-ux-stepN-*.png`）。

## 完了条件
- 全4ステップの Check 合格。モックが下書き感を脱し、実装参照として使える状態。

## 運用メモ（Sonnet 委譲の実際）
- 委譲モデル `claude-sonnet-5-5`（provider `my-commandcode-claude`）は**長いセッションで compaction 後に stall**（応答が途中で止まり summary を返さない。signature バグ系）。作業本体は stall 前に適用されることが多い。
- 対策: 各ステップは**1セッション1プロンプト・スコープを小さく**。停止を前提に、**適用結果はメイン（オーケストレータ）が Playwright で検証**する。まとめ文は当てにしない。
- 検証は本計画の Check 方法に従う。stall しても適用結果が健全ならステップ完了とみなし、次ステップへ進む。

## 委譲先の変更と手順の作り直し（2026-10-14 21:30 時点の決定）
背景: provider `my-commandcode-claude` は commandcode の週次上限（reset 2026-10-19 10:28 JST）と insufficient credits で使用不可。`my-commandcode` は同一 apiKey のため同じ上限に当たる。`mycommandcode2` は別 apiKey。
- **委譲先: provider `mycommandcode2-claude` / model `claude-sonnet-5-5`**（`~/.config/opencode/opencode.jsonc` に 2026-10-14 23:0x 追加、npm `@ai-sdk/anthropic`, baseURL `https://api.commandcode.ai/provider/v1`）。
  - 理由: commandcode の `api.commandcode.ai/provider/v1` は **claude 系を Anthropic Messages 形式（`/provider/v1/messages`）でのみ**受付、`deepseek/*` は OpenAI 形式（`/chat/completions`）。`mycommandcode2` は `@ai-sdk/openai-compatible` のため claude が `Model ... is not supported on this endpoint` で弾かれていた。`my-commandcode-claude` と同構成の Anthropic プロバイダを mc2 のキーで追加した（キーは `~/.local/share/opencode/auth.json` の `mycommandcode2-claude`）。
  - 検証済み: mc2 のキーで `POST /provider/v1/messages {model:"claude-sonnet-5-5"}` → **200 / "PONG"**（クォータ制限なし）。
- **前提: opencode サーバの再起動**。opencode は起動時にプロバイダ/認証をキャッシュし、設定変更をホットリロードしない（実測: 編集後 `GET /config` に新プロバイダが出ない）。再起動で反映する。
- 委譲の衛生（レビュー指摘の反映）:
  - 各ステップは**新規セッション**（SessionId 固定を禁止。`sonnet-step.ps1` の既定 SessionId は使わない）。
  - ポーリングで `message.info.error` を検知したら**即中断し全文を出す**（600 秒待たない）。
  - プロンプトは **`write` ツールで UTF-8（BOM無し）** 作成する。PowerShell の here-string を python へパイプしてはならない（日本語が `?` に潰れる。step2b/2c で実際に発生）。
  - Anthropic の thinking 署名 400 を避けるため、セッションを再利用しない/compaction を誘発しない。

## 制約の撤回（ユーザー指示 2026-10-14）
- 「既存トークンのみ／CSS 直値色禁止」は**撤回**。色は Sonnet（設計側）が決める。私が色の正否を縛らない。
- 「CSS 追記のみ／構造を変えない」は**撤回**。フロー改善（例: 左サイドバーの検索ボックス入力で即検索）は HTML/JS 変更を伴う。
- 委譲プロンプトに上記の縛りを残さない。

## ホーム画面の要件（ユーザー指示 2026-10-14）
- 現状のモックは **Home が new chat と同じ役割**になっている。これは要件と大きく異なる。
- Home は **独立したダッシュボード／タスクセンター**として設計する（new chat とは別物。カスタマイズ可能なダッシュボード、タスクの俯瞰・通知等）。「タスクセンター＝ホーム」。

## 参考
- 設計書 `createcode-app-design-2026-10.md` §3 サーフェス表（S0–S22）
- 差分レポート `createcode-chatgpt-log-diff-2026-10.md`（未反映53件。今回はモックUXのみ。設計反映は別計画）

## 実行ハーネスと再発防止策（2026-10-15）
障害: opencode サーバを 4096 と 4097 の2本同時起動したところ、同一 `opencode.db`（4.3GB）を2プロセスが書いて SQLite ロック競合 → UI フリーズ。デスクトップアプリは 4096 に接続しているため 4096 再起動はGUIセッションを落とす。

- **禁止**: 同一データディレクトリで `opencode serve` を2本以上起動しない。設定反映は必ず単一サーバの再起動で行う。
- 検知/掃除: `opencode-server-guard.ps1`（`-KillExtra` でクライアント未接続の野良を停止、DB/WAL サイズ警告）。
- 委譲は**デタッチ実行**に統一: `run-delegation.ps1`（`-Restart` で再起動→委譲、`message.info.error` を即検知、結果を `%TEMP%\opencode-delegate\<Title>.out.txt` と `.log` に書く）。呼び出し元セッションが落ちても作業が残る。
- thinking 署名エラー対策: `mycommandcode2-claude` の `claude-sonnet-5-5` に `"reasoning": false` を設定（thinking ブロックを発生させない）。反映にはサーバ再起動が必要 → `run-delegation.ps1 -Restart` で同時に行う。
- 未対応: `opencode.db` 4.3GB（肥大）。アーカイブ/整理は別途要承認。

## Step1 の結果（2026-10-15 0:12）
- 委譲セッション `ses_ec50e50d8ffeJ3XVlMdbr7vS2y` は最後に thinking 署名エラーで停止したが、**編集は適用済み**（`docs/archive/createcode-app-mock-2026-10.html` 88,486 → 95,802 バイト）。
- バックアップ: `%TEMP%\opencode\mock-backup-before-step1.html`（88,486 バイト）。
- 検証（Playwright: console 0 / 重複id 0 / 9組合せ hScroll 0 / AA）は未実施。

## Step2 の結果（2026-10-15 07:45）
- playbook を一次情報で見直し、独立レビュー後に修正: `createcode-ui-prompt-playbook-2026-10.md` に §4.2 フロー/状態/IA 出力、§4.3 差分ルール、§4.4 受け入れ基準、§5 手順 0–9、§6 適用計画（53件のサーフェス別チェックリスト・1ターン1画面・Home 先行）を反映。
- Home（S0＝タスクセンター）の新デザインを Sonnet で生成（委譲 Title=`ux-build`、セッション `ses_ec22b268affenWOEW26NJPepCX`）。成果物 `docs/archive/createcode-home-design-2026-10.html`（392 行・26,411 B・単一静的・`#cc-home-design` にスコープ）。
  - 採用方向 "Graphite Ledger": bg #0E1116 / surface #161B22 / accent #4FD1B5 / attention #F2B84B / IBM Plex Sans + JetBrains Mono。固有要素＝各タスク行の「チェックポイント・レール」。
  - 要件 1–9（§C item 129）をすべて可視化: ダッシュボード（進捗バー/稼働中セッション/AI日次ニュース）、通知ベル＋未読バッジ、全体/プロジェクト切替、4タブ、未読優先＋30日アーカイブ、通知既読とタスク進行の独立、バックグラウンド継続、empty/loading/error/disabled。
- 検証（Playwright 実ブラウザ, http://127.0.0.1:8791/createcode-home-design-2026-10.html）: console エラーは favicon 404 のみ／重複 id 0／hScroll 0（1024/1280/1440 × 560/760/900）／テキスト 175 要素すべて WCAG AA（最小比 6.24）。a11y 微修正 1 件（装飾ドットに aria-hidden）適用。
- 注意（75 行の訂正）: `reasoning:false` でも thinking ブロックは発生し、**compaction 後に署名エラー(400)** になる（`ux-home`/`ux-home2` で実測）。サーバ再起動を避ける対策は **セッションを短く保つ**（1 応答で完結、95KB の mock を読ませない、独立ファイルに出力）。恒久対策 `prefix_mismatch_behavior=drop_block` + `anthropic-beta: thinking-binding-controls-2026-08-01` は要再起動のため未対応の宿題。
- 出力上限: モデルの output 上限 32,768 で巨大 write が途中切断（`ux-home3` finish=length）。設計ファイルは ≤650 行に保たせること。

## Step3 の結果（2026-10-15 13:44）
- S5 Changes（差分ビューア、§D 33/34/36/37）のデザインを Sonnet で生成（委譲 Title=`ux-changes`）。成果物 `docs/archive/createcode-changes-design-2026-10.html`（278 行・25,652 B・`#cc-changes-design` にスコープ）。Visual は Home と同じ Graphite Ledger トークンを再利用（プロダクト内一貫性のため。playbook §4.1 の「方向 4 案」は Home で確定済みなので省略）。
  - 要件 1–6 を可視化: PR 風 unified/split 差分（path・±数・Viewed・行番号）、解決済/未解決スレッド（path+before/after 行+スニペット）、行コメント→中央 AI チャットへ投稿＆AI 応答中、コメント保存と AI 応答の別状態（応答失敗＋「応答のみ再試行」＋二重送信防止注記）、自動マージ/競合（`<<<<<<<` 行＋Keep ours/Keep agent）、empty/loading/error/disabled。
- 検証（Playwright 実ブラウザ）: console エラー 0（favicon も 404 なし＝Font 由来の RN なし）／重複 id 0／hScroll 0（1024/1280/1440 × 560/760/900）／テキスト 181 要素すべて AA（最小比 6.24）／ボタン名なし 0／24px 未満ボタン 0。
- 次の設計対象（§6.2 順）: S6 Files/Editor → S8 Browser/Preview → S9 Activity/Tasks → S13–S20 管理群。

## Step4 の結果（2026-10-15 13:52）
- S6 Files/Editor（§D 33/34/35/46/135）のデザインは Sonnet が `ux-files` 委譲の write まで完了し、週刊制限エラー前にファイル確定。成果物 `docs/archive/createcode-files-design-2026-10.html`（253 行・25,981 B・`#cc-files-design` にスコープ）。
  - 要件 1–7 をマークアップ確認: ツリー＋git 印（M/U/A・AI 変更）・「already open」、タブ帯＋未保存ドット、行番号＋ハイライト、Autosaved チップ＋Save/Ctrl+S、AI 変更バナー（自動マージ/競合）、Restore tabs on launch、empty/loading/読み取り不可/disabled。
- 検証（Playwright 実ブラウザ）: ページエラー 0／重複 id 0（全 19）／hScroll 0（1024/1280/1440 × 560/760/900）／テキスト 100 要素すべて AA（最小比 6.24）／無名ボタン 0／24px 未満ボタン 0／見出し h1→h2→h3 正常。
- **Sonnet の週刊使用量が上限到達**（`ux-files` 13:51:32 `You've reached your weekly usage limit`。復活 2026-10-21T12:10:04Z = 10-21 21:10 JST）。ため (A) S8/S9/S13–S20 のデザイン生成、(B) 53件反映の残り、(C) mock 統合、(D) 独立レビュー（Sonnet 系）は **10-21 21:10 JST 以降に再開**。それまでは Sonnet を使わない作業（検証・記録・Go 側実装）のみ進める。

## Step5 の結果（2026-10-15・独立レビューの代替実施）
- 3 デザイン（S0/S5/S6）の独立レビューを同一コンテキストで代替実施（真の別セッション・レビューは Sonnet 復活後に再実施）。
- 追加検査（`%TEMP%\opencode\check-designs.py`）: 各ファイル内の id 重複 0、3 ファイル間の id 衝突 0、CSS は全て `#cc-*-design` にスコープ（@keyframes/@media を除く）。
- 検出・修正 P1: `@keyframes cc-sh` が Home と Files で同名（定義は同一で無害だったが、mock 統合時の上書き防止のため `cc-h-sh` / `cc-f-sh` に分離。Home は Playwright で `animation-name: cc-h-sh` の解決を確認、Files は静的に参照・定義の一致を確認）。
- P0 なし。残る低リスク: `ccpu`/`ccsh`（Changes）、`cc-blink`（Files）、`cc-pulse`/`cc-slide`（Home）は現状衝突なし。mock 統合時に再検査する。

## Step6 の結果（2026-10-15・mock 統合 Home）
- ユーザー指示により旧 Home は削除せず温存。`createcode-app-mock-2026-10.html` を編集（バックアップ `%TEMP%\opencode\mock-backup-before-taskcenter.html`）。
  - `#homeView` の中身を新 Task-Center に置換（`createcode-home-design-2026-10.html` を iframe で埋め込み。単一ソース・差分最小・可逆）。
  - 旧 new-chat ヒーローは markup 無改変のまま新 `#newsectionView` に移動（`homeinput`/`homesend` の id と JS 配線はそのまま有効）。
  - サイドバーに「New section」ボタン（`#sbnewsection`）追加、`setView` に `view-newsection` を拡張、`showNewsection()` を `showHome()` と対称に追加。既存の home/conv/search 切替は無改変（タブ選択で自動的に newsection を抜ける）。
- 検証（Playwright 実ブラウザ）: console エラー 0／重複 id 0／Home→Task Center iframe 読込（`#cc-home-design` 有）／New section→旧 Home（"What should we build?"）表示／Home で復帰／旧 Home の入力→送信ボタン有効化が動作。
- 追修（ユーザー指示）: 「New section」ボタンはビュー切替ではなく**タブを増やす**方式に変更。`setActive` が `dataset.view==='newsection'` のタブでは `setView('newsection')` へ分岐、`showNewsection()` は同タブの検索→無ければ作成（`dataset.view='newsection'` 付与）→`setActive`。2 度押しで重複作成しないこと、タブ直接クリックでの表示、Home 復帰後のタブ残存を実ブラウザで確認（エラー 0）。
- 追修（ユーザー指示）: 旧 Home の入力文を**会話の初回メッセージとして注入**＋**タイトル更新**。`startFromHome()` がタブ作成（仮題 "New chat" のまま）→会話クリア→全文を最初のユーザー吹き出しに挿入。タイトルは入力文から付けず、初回 AI 返答（および圧縮後初回応答）で `retitle` が付与。実ブラウザで確認: 作成時 "New chat" 維持・初回発言あり・AI 返答でタイトル付与・エラー 0。新規ヘルパー `addUserMessage` / `addAIMessage` / `retitle` / `simulateCompact` を追加（`textContent` のみで挿入し HTML 注入なし）。`addAIMessage` は `compacted` または `autotitle` フラグ時にタイトルを再更新して旗を落とす（＝新規作成時・圧縮後初回応答時の更新ロジック）。実ブラウザで確認: 入力全文が初回発言・タイトル 40 字・`simulateCompact` 後の AI 返答でタイトル再更新・エラー 0。実 AI・実圧縮との配線はアプリ側の宿題（mock はフックまで）。
