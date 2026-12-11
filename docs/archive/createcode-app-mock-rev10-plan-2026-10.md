# モック再品質化 + Home 画面 計画書（第10改訂）

プレイブック `createcode-ui-prompt-playbook-2026-10.md` の rubric を既存の会話画面群に適用し、あわせて未定義だった **Home 画面**（着地ビュー）を新規作成する。

- 作成: 2026-10-14
- 対象: `docs/archive/createcode-app-mock-2026-10.html`（主）+ 設計書 `createcode-app-design-2026-10.md`
- 予定終了: 承認後 約 90 分

## 1. 目的

1. 既存モック（会話/承認/変更/コンソール/設定/パレット）を、客観基準（トークン厳守・WCAG・状態網羅・情報設計）へ適合させる。
2. 現モックに無い **Home 画面**（アプリ起動直後／サイドバー Home 選択時の着地ビュー）を作成する。現状はサイドバーに "Home" の項目があるだけで実画面が存在しない。

## 2. 監査結果（現行モックの問題点・再品質化）

### P0 トークン厳守（機械的・低リスク）
- **トークン外のハードコード色**: `#7a5200`（ask/risk 見出し）, `#11633f`/`#8c2431`（diff テキスト）, `#9ad1ff`/`#d7dbe3`（console）, `rgba(245,158,11,.07/.10)`, `rgba(15,17,21,.14)`/`rgba(20,22,27,.04/.28)`（影）, `#7C3AED`/`#2563EB`（グループ色）, 各所の `#fff` → CSS 変数化（新 alias を追加）。
- **radius scale 外**: `.tool .tag`/`.chip`/`.switch` の裸の `999px` → `--cc-r-full` として名付ける。
- **spacing 4px grid 外**: `gap:3/2/6/10px`, `padding:1px 7px` 等 → `--cc-s*` / grid 倍数へ。※高さ（タブ30/ボタン28 等）は意図値なので**触らない**（回帰回避。対象は gap/padding のみ）。
- **字階が 10 種超**（18/16/13.5/12.5/12/11.5/11/10.5/10/9）→ 5 段（display / content / ui-sm / code / terminal）へ統合。

### P1 アクセシビリティ（客観基準）
- **コントラスト AA 未達（既知）**: tertiary/白=3.71、白/accent #4176E6=4.23。→ 各ペアを WCAG で再計算し、本文 AA（4.5:1）／大・アイコン AA（3:1）を満たす値へ調整（例: tertiary を darken、`--cc-alias-accent-strong` を新設）。非テキスト用途にしか使えない値は「用途限定」を明記。
- **ARIA 欠落**: `.switch`（role="switch" aria-checked）, `.overlay/.modal`（role="dialog" aria-modal aria-label）, `.tab`（role="tab"）, `.set-nav a`（role 付与）, `.win-dots i`（aria-hidden）。キーボード操作を成立させる。

### P2 情報設計・状態
- **S10 設定ナビが 21 項目フラット** → §4 の namespace に沿ってグループ見出しで分割。
- **empty / loading / disabled 状態が無い** → Changes・Console に empty 状態、`.btn:disabled`、リスト skeleton を最小追加。
- **実 UI に設計説明文**（Console の説明、設定末尾の "(design doc §4)"）を撤去。
- **文言統一**（CTA とタイトル、状態語）。

### P3 既定解の脱却（任意・最小）
- タブ active の上端 accent ライン等の一般的表現を dsh 準拠へ寄せる。効果が薄ければスキップ（scope 最小優先）。

## 3. Home 画面（新規作成・プレイブック 2 パス適用）

**brief**: 目的=「すぐ入力に取りかかる、または最近のセッションを再開する」。題材=ローカルのコーディングエージェント。利用者=開発者本人。主要動作=新規セッション開始 / 最近のセッションへ復帰 / プロジェクト文脈の選択。

**ChatGPT Home 実測（2026-10-14, chatgpt.com ログアウト / `ref-chatgpt-home-loggedout-2026-10.png`）**
- メイン領域は `<h1>` の内容見出し（"どこから始めますか？"、平文・アイブロウ無し・番号無し・全大文字でない）＋ composer（添付／入力 `ChatGPT に聞く`／音声／送信は入力まで disabled）＋最下部の小さな免責1行のみ。**カード格子・ダッシュボードは無い**。
- Recent はメインではなく**左サイドバー**側。モデルは composer 内のチップ。

**設計プラン（pass 1、ChatGPT 実測を反映）**
```
main-head: "Home"
     What should we build?         ← [h1] 内容見出しひとつ（ラベル/番号/大文字なし）
  ┌───────────────────────────────────┐
  │ ⧉  > describe a task…         ◉   ⏎│   ← 添付 / 入力 / 音声 / 送信(入力までdisabled)
  │ [for CreateCode · main ▾]  [Act ▾] Model ▾ Effort ▾│  ← 文脈＋制御（静かに1行）
  └───────────────────────────────────┘
  quiet small print: / commands · $ skills · @ files
```
- Recent／プロジェクトは**サイドバー（既存）に置き、メインには置かない**（ChatGPT 準拠）。メインは hero composer ＋静かな小書きのみ。

**点検（pass 2）**: カード格子・アイブロウラベル・番号付きマーカーは題材に series が無く既定解 → 不採用。メインをカード/リストで埋めない（ChatGPT と同判断）。bold は composer 1 点のみ。

**挙動**: サイドバー `Home` を押すと `.main` が Home ビューに切替（タブは非選択になる）。Home の「最近のセッション」をクリックするとそのセッションのタブを開いて会話ビューへ。`+ New chat` / Home の hero からも新規タブ。既存の会話ビューはタブ選択時に表示。

**設計書反映**: §3 の画面表に `S0 | Home | 着地ビュー（新規セッション用 composer、Recent プロジェクト/セッション、Quick actions）` を追加。§2 の IA 図に Home を追記。

## 4. 変更対象ファイル

- `docs/archive/createcode-app-mock-2026-10.html`（主・再品質化 + Home ビュー追加）
- `docs/archive/createcode-app-design-2026-10.md`（S0 Home 追加 / S10 ナビ構成 / 字階・トークン追記）
- `docs/archive/createcode-trace-136.csv` は**変更しない**（機能台帳であり画面 ID 台帳ではない）

## 5. 手順

1. Home ビュー追加: `data-view` 方式で `.main` を会話/Home で切替。Home の HTML/CSS を §3 の設計プラン通りに。
2. P0: トークン追加（`--cc-*` のみ）・字階統合・gap/padding の grid 化・radius 明示。
3. P1: コントラスト再計算と調整、ARIA 付与。
4. P2: S10 ナビのグループ化、empty 状態、説明文撤去、文言統一。
5. P3: 上端 accent ラインの可否判断（スキップ可）。
6. 設計書反映。
7. Check（§6）。
8. 独立レビュー（別コンテキスト）へ diff と本計画を渡す。

## 6. Check（コマンド・実データで証明）

- **回帰（既存）**: タブ切替/閉じる/新規/Ctrl+W/Ctrl+Shift+T/Ctrl+Tab/Ctrl+1-9、グループ折畳、Goal pop、ask dock 折畳、右カラムドラッグ、右上タブ切替、settings open/close、palette open/close、sidebar `Ctrl+B`、右 `Ctrl+Alt+B`。Playwright 実クリック。
- **Home**: サイドバー Home → Home ビュー表示 & タブ非選択。Recent クリック → 該当タブ開＋会話表示。hero から新規。`Home`→`会話`→`Home` 往復で状態が壊れない。
- **レイアウト**: 1024/1280/1440 幅 × 560/760/900 高。viewport 外要素 0、横スクロール 0、コンソール error 0。
- **コントラスト**: 対象ペアの比を一覧提示。本文 AA／大・アイコン AA を満たす。未達は残さない。
- **成果物**: スクショ再取得（home / expanded / collapsed / settings / palette / console / changes）。

## 7. 担当・リスク

- 実装は**メインが直接**（単一ファイル・全域密結合で並列分割不可。プレイブック §4.2 の最小差分配分）。
- 最大リスク: トークン厳守が既存レイアウトを崩すこと。→ 高さ・構造は触らず色/字階/gap/padding/ARIA に限定。崩れは Check で検出して差し戻す。
