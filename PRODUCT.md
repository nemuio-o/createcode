# CreateCode PRODUCT.md

画面・操作・エージェントの振る舞いを設計・修正する前に読む「誰が・いつ・何を判断するか」の正本。
見た目の決まりは [`DESIGN.md`](DESIGN.md)、`v0.10.0` までの工程は [`docs/createcode-v0.10.0-roadmap.md`](docs/createcode-v0.10.0-roadmap.md)。
事実（コード確認済み）と `v0.10.0` 目標を区別して記し、未確認事項を推測で埋めない。

## 1. 利用文脈（3 OS・マルチサーフェス）

- **製品**: CreateCode — ローカルファーストの AI コーディングエージェント作業台（Go コアエンジン＋Wails v3 デスクトップ＋Web/PWA＋CLI、`v0.11.0+` で Capacitor v9 モバイル追加予定）。
- **使う人**: 複数リポジトリ・複数タスクを並列で AI に委譲し、計画承認・差分検証・軌道修正を自分の手で行う開発者。
- **対象サーフェスと役割分担（`v0.10.0` 目標）**:
  - **Desktop（Windows / macOS / Linux — Wails v3 + React 19）**: 主戦場。FHD/WQHD 全画面および 1/2・2/3・1/3・4 分割でエディタ・ブラウザと並べる。並列 worktree 管理・計画承認・全展開差分レビュー・内蔵端末・設定を担う。
  - **Mobile（iPhone / Android — Tailscale `tsnet` + PWA、`v0.11.0+` で Capacitor v9）**: `v0.10.0` では**実験的**（未対応・リリース検証なし・実機受け入れなし）。正式対応は `v0.11.0` 以降。外出先・離席時の司令塔として、**進捗確認・通知タップからの即承認/却下・中断・短文/音声指示**に絞る。長大な差分精読や詳細設定は追わない。
  - **Web（`createcode serve --web`）**: ブラウザから同一 UI へ接続するローカル/Tailscale 共通面。
  - **CLI（`createcode`）**: ターミナル直結・ヘッドレス実行・スクリプト連携（トークン単位ストリーミング・`/rewind` `/tree` `/fork`）。
  - 窓サイズごとの情報計画：[画面の大きさの計画](docs/archive/createcode-screen-size-information-plan-2026-12.md)。
- **いちばん大事な 5 つの動詞**:
  1. **気付く・決める**: AI の判断待ち（計画・高リスクコマンド・質問）を 3 デスクトップ OS どこにいても即座に知り、その場で決める。
  2. **見守る・止める**: 並列実行中の進捗と停止理由を把握し、必要なら即中断・巻き戻す。
  3. **頼む・軌道修正する**: 実行中でもキューへ追加入力し、新規タスクや会話を迷わず始める。
  4. **確かめる**: 変更・差分・端末・テスト結果を省略なしで検証する。
  5. **見渡す・再開する**: 複数プロジェクトとワークツリーを横断し、途中の仕事から再開する。
- **画面の目的**: 宣伝ページではなく高密度な作業道具。飾りや説明文より「状態を見る・判断する・操作する」を優先する。

## 2. 画面の構成

1 回の作業では 1 画面ずつ直す（`DESIGN.md` 9 章）。

| 画面 | 中身 | 主に答える問い |
|---|---|---|
| 窓の枠 | OS 標準クローム（タイトル行＋判断待ち通知の鐘）、タブ列（Home・会話）、サイドバー（Home・検索・区画・会話・設定・接続状態） | 今どこにいて、何を待たせているか |
| Home | 初期 9 種＋追加 11 種のウィジェットをスクロールなしで棚詰め配置（判断待ち・実行中・最近の結果・続きから・プロジェクト・変更・通知・GitHub・メモ等）。仕様：[Home ウィジェット仕様](docs/createcode-home-widget-spec-2026-12.md) | 全体で今どうなっているか |
| 会話 | 見出し行（モード・状態・文脈・検索）、スレッド（計画・実行・根拠の 3 分離）、判断の欄、入力欄（実行中キュー対応） | この仕事は進んでいるか、何を決めるか |
| 作業ペイン | ファイル・端末（クロス OS PTY）・Git・差分（全展開＋インラインコメント）。＋で GitHub・ワークツリー・ワークフロー | 何が変わったか |
| 設定・検索・浮く面 | 設定一覧、検索絞り込み、コマンドパレット・クイック切替・各種ダイアログ | どう動かすか／どこにあったか |

**見つけやすさ**: 自由入力欄に加え「タスクのひな形」（最大 4 つ）を置く。**押しただけで勝手に送信しない**（入力欄に下書きを入れるだけ）。

## 3. エージェントの振る舞いと既製品超え UX 基準

| 項目 | 現在の実装（コード確認済み） | `v0.10.0` で守る UX・安全基準 |
|---|---|---|
| **自律度と承認疲労対策** | 実行モード：`build`（書き換えあり・Bearer 要）・`plan`・`ask`・`architect`。承認モード：`ask`（既定）・`classify`・`bypass`。承認記録は `~/.createcode/audit/approvals.log` | 現在のモードを見出し行に常時表示（`bypass` は明確な警告印）。**`v0.10.0` で OS サンドボックスをデフォルト有効化**し、境界内の安全な編集・通信の許可プロンプトを大幅削減する（盲目承認の防止） |
| **承認ゲート（判断の欄）** | 計画承認・コマンド承認を判断の欄に集約。拒否ルールが最優先（読むだけの道具でも拒否が効く） | 低リスクは助言型（非ブロッキング）、高リスク・境界外・破壊操作のみ契約型ゲートで止め、対象・手順・触るファイル・確かめ方と「承認・直してほしい・却下」を 1 か所に出す。モバイルの破壊操作は 2 段階/スワイプ確認 |
| **信頼境界（Workspace Trust）** | `.createcode/permissions` がリポジトリ側設定として読まれる経路あり（未隔離） | **`v0.10.0` 必須**: 未信頼リポジトリは Restricted Mode で開き、明示的 Trust 付与まで `.createcode/permissions` の事前 allow とエージェント自動実行を遮断する。ローカル MCP 起動前に実行コマンド全文の同意を求める |
| **割り込み・キュー・復元** | 停止時に実行と承認待ちをキャンセルし、`/runs/{id}/intents` に `ok`/`error`/`unknown` を記録。fork・巻き戻しプレビュー・チェックポイント復元あり。失敗手順からの再試行可否 API は未実装 | 実行中の追加入力はグレー表示でキュー積み、`Esc` 単押しで作業保持のまま中断、`Esc×2` / `/rewind` で「コードのみ / 会話のみ / 両方」の粒度復元。停止直後は「済んだ / 結果不明 / 未着手」を並べて表示 |
| **上限と誠実な表示** | 目標実行は `max_turns` で停止（理由 `max-turns`＋「目標を再開」）。wall-clock timeout は `timeoutSeconds`／`CREATECODE_RUN_TIMEOUT`（停止理由 `wall-clock`、失敗した手順から再試行可、費用・トークン合計は `/api/v1/usage`・`/api/v1/sessions/{id}/usage` で取得可、単価不明時は `cost` が null） | 上限停止時は理由と再開導線を出す。**取得できない費用・件数・結果を 0 や空欄で誤魔化さず「取得できません」と明記する**（`v0.10.0` で費用/timeout API 接続） |
| **拒否とエラー** | `internal/denial` が「何が起きたか・境界の理由・次の行動」を返す | 擬人化・迎合文言を避け、理由・足りない権限・次の具体操作をメイン作業領域の近くに出す |
| **機密と文言** | 鍵・トークンは非表示・非ログ。英語正本＋`t(en, ja)`、絵文字なし | 判断に不要な秘密やフルパスを隠す。作業の言葉（「実行中」「承認待ち」）で統一し、主語は利用者 |

## 4. 確かめるときの本物に近いデータ（OSS 公開安全版）

Lorem ipsum は使わない。長い文・空・失敗・一部だけ・結果不明を必ず含め、個人情報や実在の私的プロジェクト名を混ぜない。

```json
{
  "sessionTitle": "AcmeLedger の請求 API に、キャンセル理由の記録と Webhook 通知を追加し、既存テストをすべて通す",
  "mode": "build",
  "approvalMode": "ask",
  "status": "waiting_for_approval",
  "decision": {
    "kind": "plan",
    "summary": "キャンセル理由カラムをマイグレーションで追加し、API・UI・単体テストを更新する",
    "steps": [
      "migrations に cancel_reason カラムを追加する",
      "POST /invoices/:id/cancel で理由を受け取り検証する",
      "Webhook 通知を非同期ジョブで送信する",
      "単体テストを 3 件追加して全件通す"
    ],
    "files": [
      "apps/api/src/routes/invoices.ts",
      "apps/api/migrations/0012_cancel_reason.sql",
      "apps/web/src/routes/invoices/+page.svelte"
    ],
    "checks": [
      "pnpm --filter api run test",
      "ステージング環境で 1 件だけキャンセル通知の到達を確認する"
    ],
    "waitingSince": "12 分前"
  },
  "commandDecision": {
    "kind": "command",
    "command": "pnpm --filter api exec db-migrate up --env staging",
    "reason": "外部のステージングデータベースにスキーマ変更を適用するため"
  },
  "planSteps": [
    { "label": "README と既存のルートを読む", "state": "completed" },
    { "label": "変更の計画を作る", "state": "completed" },
    { "label": "計画の承認を待つ", "state": "waiting_for_approval" },
    { "label": "migrations を追加する", "state": "pending" }
  ],
  "stoppedRun": {
    "status": "cancelled",
    "intents": [
      { "tool": "edit", "target": "apps/api/src/routes/invoices.ts", "outcome": "ok" },
      { "tool": "bash", "target": "pnpm --filter api run test", "outcome": "unknown" }
    ],
    "expiredApprovals": 1
  },
  "longPath": "workspace/acme-ledger/apps/web/src/routes/(billing)/accounts/[accountId]/invoices/history/+page.svelte",
  "emptyState": "まだ仕事はありません。下の入力欄から頼むか、ひな形を選んでください。",
  "errorState": "モデルへの接続が時間切れになりました。済んだ 2 つの手順は残っています。この手順からやり直せます。",
  "partialState": "GitHub に接続していないため、ブランチの保護状態は分かりません（ローカルの 12 件だけ表示）。",
  "unknownValue": "費用：取得できません（0 ではありません）"
}
```

## 5. CreateCode だけの特徴（Swap Test）

- **核となる 1 つ**: **判断の欄（Decision Bar）**。複数プロジェクト・複数ワークツリーから集まった「あなたの判断待ち」を、計画の中身（手順・触るファイル・確かめ方）ごと入力欄のすぐ上で読み、デスクトップでもスマホのロック画面/通知からでも迷わず決められる。どの画面サイズでも件数を隠さない。
- アプリ名を入れ替えても成立する汎用 AI チャットに寄っていたら失敗のサイン。判断の欄・並列プロジェクト見渡し・全展開差分・正直な「不明」表示を常に前面に出す。
