# CreateCode UI プロンプト・プレイブック

AI に UI を作らせるときの「プロンプトの書き方」の一次情報をまとめ、CreateCode の UI 作成にそのまま使えるテンプレートに落としたもの。

- 作成: 2026-10-14
- 出典: 下記「7. 出典」（公式ドキュメント・公式ブログ・公式 skill のみ。取得日 2026-10-14）
- 対象モデル: Claude Sonnet 5 / 5.5（本プロジェクトの実モデル `claude-sonnet-5-5`）、および汎用（GPT-5 系のゼロ→1 手法も収録）

---

## 1. 使い方

UI を作る/直す前に、この文書の「4. テンプレート」を埋めてから生成する。生成後は「5. 手順」の Check を実データ（ブラウザ実機）で行う。

核心は 3 点だけ:

1. **具体を書く**（曖昧・主観語は効かない。Sonnet 5 は「clean にして」で別の固定パレットに移るだけ）
2. **2 パスで作る**（設計プラン → テンプレ判定で自己レビュー → 実装）
3. **判定基準（rubric）を先に決めてから自己採点**させる

---

## 2. 一次情報の要点

### 2.1 全モデル共通（Anthropic「Prompting best practices」「Best practices for 2026」）

- **明確・直接に**: 出力形式と制約を具体的に指定。順序や網羅性が重要な手順は番号付きで列挙。「基本を超えて作り込め」等は明示的に要求しないと出ない。
- **なぜ（動機）を添える**: 「なぜその制約があるか」を書くと関連判断まで正しくなる。例: "応答は TTS で読み上げるので三点リーダーを使わない"。
- **例を使う**: 形式・トーン・構造は few-shot が最も確実。`<example>` で囲む。まず 1 例から。
- **XML タグは複雑な混在プロンプトでのみ有効**（新しいモデルは見出し・空白・明白な言い回しで足りる）。構造化には依然有効。
- **ロールは軽く**: 「あなたは優秀なアシスタント」程度で十分。過度なロール固定は性能を落とす。
- **不確実性の表明を許可**: 「断定できないならそう言え」で幻覚が減る。
- **形式を制御**: 「〜するな」ではなく「〜せよ」で書く。プロンプト自身の書式が出力の書式に伝染する。
- **プロンプト連鎖**: 複雑な要件は段階分割（設計 → レビュー → 改良）の方が精度が上がる。
- **自己チェック**: 「終える前に基準に対して検証せよ」を末尾に足すと取りこぼしが減る（Opus 5 では過剰検証になるので外す）。
- **矛盾を潰す**: 矛盾・曖昧は新しいモデルほど reasoning を浪費して品質を落とす。プロンプト群は定期的に矛盾レビューする。

### 2.2 モデル別（Anthropic「Prompting Claude Sonnet 5 / 5.5」）— 本プロジェクトの実モデル

- **Design and frontend defaults（最重要）**: Sonnet 5 はオープンな UI 依頼で**固定のハウススタイルに落ちる**。ダッシュボード・開発ツール・エンタープライズでは浮く。効くのは次の 2 つだけ:
  1. **具体的な代替を指定する**（抽象語で否定しても別の固定パレットに移るだけ）: トーン、角丸、余白、書体、配色を具体的に与える。
  2. **先に選択肢を出させて選ばせる**: 「実装前に、この要件に沿う 4 つの視覚方向（bg hex / accent hex / 書体 / 一行の根拠）を提案し、選ばせてから 1 つだけ実装」。（`temperature` が使えない Sonnet 5 では、これが多様性を出す推奨手段）
- **AI っぽさ（"AI slop"）回避スニペット**（公式が提示）:
  ```
  <frontend_aesthetics>
  NEVER use generic AI-generated aesthetics like overused font families (Inter, Roboto, Arial, system fonts), cliched color schemes (particularly purple gradients on white or dark backgrounds), predictable layouts and component patterns, and cookie-cutter design that lacks context-specific character. Use unique fonts, cohesive colors and themes, and animations for effects and micro-interactions.
  </frontend_aesthetics>
  ```
- **文字どおり解釈する（リテラル）**: 低 effort ほど明確。1 箇所への指示は他に勝手に一般化しない。「全セクションに適用」等、**範囲を明示**する。
- **effort**: Sonnet 5 は既定 `high`。最難のコーディング/エージェント作業は `xhigh`。Sonnet 5.5 は agentic coding なら `medium` 〜 `high`。低 effort では**チェックを省く**ことがある。
- **検証の強制（coding）**: 「ビルド/型チェック/テスト等の実チェックを通してから完了報告せよ。構文チェックだけ、起動失敗は不可。依存が無いだけなら自前のパッケージマネージャで入れる」。
- **initiative/scope 制御**: 「依頼された作業が終わりチェックが通ったら止めて報告。依頼外の機能・テスト・ドキュメント・リファクタを足さない（役立つと思うなら末尾で言うに留める）」。
- **視覚入力の扱い**: 密な図表・技術図面は crop/zoom/画像にコード実行させるツールがあると精度が大きく上がる（effort を上げるより効く）。

### 2.3 フロントエンド/デザイン（Anthropic 公式 `frontend-design` skill）

- **主題に根ざす**: 何の UI か・誰向けか・主目的は何かを先に確定してから設計する。題材の業界・語彙が独自性の源。
- **2 パス**: ①設計プラン（色 4–6 の hex / 書体と役割 / レイアウト概念＋ASCII ワイヤーフレーム / 原則）→ ②**そのプランを題材に対し「これは誰にでも出す既定解では？」と自己点検し、既定解なら差し替えて理由を言う** → ③実装。
- **タイポグラフィ**: 1〜2 ファミリー。既定フォントは使わない。Elements of Typographic Style のスケールに沿った明示的な字階。行長 <80 字。見出しで 1 語だけ italic/色替え、は既定の類（やらない）。
- **構造は情報**: 罫線・番号・見出しラベルは装飾でなく情報。番号（01/02/03）は実際に系列のときだけ。
- **モーション**: 自発モーションは控えめに 1 つの演出へ。「全カードに fade-and-slide-up」「全要素に hover」は AI 生成の典型。操作への応答は歓迎。
- **抑制**: 派手さは 1 箇所に集中、周囲は静かに。品質の床は宣言せず満たす（モバイル対応・可視キーボードフォーカス・reduced-motion 尊重・色の調和・視覚的アクセシビリティ）。**スクショで自分を見て批評する**（"a picture is worth 1000 tokens"）。シャネルの格言＝家を出る前に鏡を見てアクセサリーを 1 つ外す。
- **文言も設計**: ユーザー視点の平易な名前（「通知」であり「webhook config」ではない）。能動態。CTA は結果を言う（"Save changes"）。失敗・空状態は次の行動を示す。エラーは謝らず、曖昧にしない。

### 2.4 ゼロ→1 アプリ（OpenAI「GPT-5 prompting guide」）

- **自己反省ループを先に作らせる**: 「まず 5–7 カテゴリの rubric を頭の中で作り、その rubric に照らして最高の解になるまで内省と反復をせよ（rubric はユーザーに見せない）」。
- **UI/UX ベストプラクティスを明示**（公式の `ui_ux_best_practices` 相当）:
  - 視覚階層: フォントサイズ/ウェイトは 4–5 種まで
  - 色: 中性 1 + アクセント 2 まで
  - 間隔: 4 の倍数（padding/margin）
  - 状態: skeleton / hover で操作可能性を示す
  - アクセシビリティ: 意味論的 HTML と ARIA、既製の accessible 部品
- **既存コードベースへの整合**: `package.json` 等を読んで既存スタックに合わせる。プロンプトに `guiding_principles` / `frontend_stack_defaults` / `ui_ux_best_practices` を分けて書くと指示遵守が上がる。
- **矛盾を放置しない**（前述）。
- **metaprompt**: うまくいかないプロンプトを自分自身に改善させるときは「望む挙動 / 実際の挙動 / 最小の追加・削除」を明示して依頼する。

---

## 3. UI が「テンプレ」になる既定解（frontend-design skill の列挙）

生成 UI が集まる典型（どれも「既定解」であり、題材に対する選択になっていない）:

1. 温かいクリーム背景（≈#F4F1EA）＋ 高コントラストのセリフ見出し ＋ テラコッタ系アクセント（≈#D97757）
2. ほぼ黒背景 ＋ 単一の蛍光アクセント
3. 新聞調（ヘアライン罫線・角丸ゼロ・密な多段）
4. SaaS カード・キット（同一角丸・同一の薄い灰色影 `rgba(0,0,0,.1)`・装飾のグラデ）
5. 題材無関係なテンプレ装飾: 全大文字のアイブロウラベル、中黒区切り（A · B · C）、`WORD — fragment`、#0B0B0B 等の濁った黒、小データラベルの等幅、末尾「→」

→ 既存トークン（`--cc-*`）への寄せは「プロダクト内の一貫性」には効くが、**「既定解バイアス回避」には効かない**（`--cc-*` の text primary `#0F1115` はスキルが挙げる「濁った近黒」の tell に該当）。新デザインの独自性は brief 固有の方向で別途作る。

---

## 4. CreateCode 用テンプレート

### 4.1 モック内の新規セクション/画面の生成（2 パス・コピペ用）

成果物は `docs/archive/createcode-app-mock-2026-10.html`（単一静的 HTML、CSS/JS 同梱、CDN 禁止）。既存の見た目・トークン・命名は**拘束しない**。mock は配置確認のために使うだけ。以下を brief に沿って埋める。

```
あなたは CreateCode のリードデザイナー兼フロントエンド実装者。

<brief>
目的: <この画面がユーザーに果たす仕事を 1 文で>
題材: CreateCode — ローカルで動くコーディングエージェントのデスクトップアプリ（Wails v3 + WebView, Go サーバーと API 越しに通信）
利用者: <誰か>
主要動作: <この画面で起きること>
成果物: docs/archive/createcode-app-mock-2026-10.html への追記/差分（単一静的 HTML。CDN・外部ライブラリ禁止）。既存の見た目は破棄してよい。
</brief>

<design_system>
既存の --cc-* は流用しない（配置確認用モックの見た目は破棄してよい）。
実装前に、この brief に固有の視覚方向を 4 つ提案せよ（各: bg hex / accent hex / 書体名 / 一行の根拠）。
1 つ選ばれたら、その方向のトークン（4–6 色 + 字階 + 角丸 + 余白スケール）を自分で定義して明示せよ。
色は中性 1 + アクセント 2 まで。余白は 4 の倍数。字階は 4–5 種。
書体: 本文/見出し/コードの具体名を 1–2 種選び、理由を言え。Inter/Roboto/Arial/system は禁止。等幅はコード/識別子のみに限定する。
</design_system>

<constraints>
- UI 文言・コード識別子は英語。
- ライト/ダーク両方を想定。可視キーボードフォーカス、reduced-motion を尊重。
- WCAG AA（本文 4.5:1、UI 3:1）を満たす。
- 1024/1280/1440 幅 × 560/760/900 高で横スクロールを出さない。
</constraints>

<process>                   # 2 パス
1. いきなりコードを書かない。まず設計プランを出す:
   - 視覚方向 4 案（bg hex / accent hex / 書体 / 根拠）
   - 選んだ方向のトークン一式
   - レイアウト: ASCII ワイヤーフレーム + 整列方針
   - 原則: この画面を固有にする要素（1 つ）
2. そのプランを brief に照らし、「誰にでも出す既定解」になっていないか点検する。
   既定解なら差し替え、変えた点と理由を言う。
3. 点検後にのみ実装する。
</process>

<frontend_aesthetics>
NEVER use generic AI-generated aesthetics like overused font families (Inter, Roboto, Arial, system fonts), cliched color schemes (particularly purple gradients on white or dark backgrounds), predictable layouts and component patterns, and cookie-cutter design that lacks context-specific character. Use unique fonts, cohesive colors and themes, and animations for effects and micro-interactions.
</frontend_aesthetics>

<rubric>                   # 自己採点（内部で。最大 7 カテゴリ）
1. 指定方向・トークンの厳守  2. 視覚階層（字階 4–5・余白 4 の倍数）
3. 情報設計（構造が情報を担う）  4. 状態（empty/loading/error/hover/focus）
5. アクセシビリティ（コントラスト AA・focus 可視・reduced-motion）
6. スコープ厳守（依頼外を足さない）  7. 実測で崩れない（1024–1440 幅, 560–900 高）
最大 2 回まで作り直す。2 回で満点に達しない場合は未達カテゴリと理由を報告して止める。
</rubric>

<output>
設計プラン → 実装（createcode-app-mock-2026-10.html への追記/差分）→ 実測 Check の順に報告。依頼外の追加はしない。
</output>
```

### 4.2 画面フロー・状態・IA の設計（必須・見た目と別に出力）

要件の多くは見た目ではなくフロー。§4.1 の実装前に次を出力させる。

```
<flow_design>
1. ナビゲーション: この画面への入口/出口（どのサーフェス S0–S22 から来て、どこへ行くか）
2. 状態表: empty / loading / error / partial / disabled / read / unread を要素ごとに列挙
3. 非同期アクションのライフサイクル: 成功 / 失敗 / 再試行 / 中断 の各経路と、その間の表示
4. バックグラウンド継続: 画面を離れても続く処理（Shell 継続、実行のバックグラウンド化等）と通知の出所
5. 通知/未読とタスク状態の独立性: どちらが何を駆動するか
</flow_design>
```

### 4.3 既存 UI の改修（差分）

```
<task> createcode-app-mock-2026-10.html の既存部分への変更。
<rule>
- 指定範囲にだけ適用する（勝手に他セクションへ一般化しない）。
- 見た目・命名は拘束しないが、既存の id と検索クラス（.search-*）は壊さない。id 重複禁止。
- 変更後、実ブラウザで当該挙動を実測し、数値（幅/高/display/コンソールエラー）で示す。
</rule>
```

### 4.4 受け入れ基準（Check コマンド／方法）

- 型・ビルド・テストが通る（該当時）。UI は**実ブラウザ**で確認（スクショ + DOM 実測: `getBoundingClientRect`、`display`、コンソール error 0）。
- 折り返し/はみ出しは 1024–1440 幅、560–900 高で実測。
- コントラストは WCAG で検証（本文 4.5:1、UI 3:1）。**新しいパレットで実測**する（旧 `--cc-*` の既知値 tertiary/白 = 3.70 ✗、白/accent #4176E6 = 4.24 ✗ は持ち込まない）。
- **配置確認**とは、要素の位置関係のみを mock で照合する意味。mock の見た目・命名は拘束力を持たない。

---

## 5. 手順（ワークフロー）

0. 要件チェックリストを用意（§6.1）。1 ターン 1 画面、末尾にカバレッジ表（ID → 済/未/理由）。
1. brief を 1 段落で固定（何の・誰の・何をする画面か）
2. §4.1 を埋めて **設計プランだけ** 出させる（視覚方向 4 案 → 1 つ選ぶ）
3. プランを「既定解か？」で点検させ、差し替えさせる（差し替え理由を言わせる）
4. §4.2 のフロー/状態/IA を出力させる
5. 実装（§4.3 の差分ルール）
6. rubric で自己採点 → 最大 2 回まで再試行（満点でなければ未達理由を報告して止める）
7. 実ブラウザで実測 Check（§4.4）→ スクショで批評（アクセサリーを 1 つ外す）
8. 独立レビュー（別コンテキスト）に {要件チェックリスト, diff, rubric} を渡す。レビューは**網羅優先**（低重大度・不確実も全て挙げ、重大度と確信度を付す。Sonnet 5 は「重大なものだけ報告」で取りこぼす）
9. レビュー指摘の P0/P1 を修正 → §4.4 を再実行 → 再レビュー

---

## 6. 適用計画（次の UI 作成）

### 6.1 要件の取り込み（53 件・取りこぼし防止）
- `createcode-chatgpt-log-diff-2026-10.md` の 53 件を、**画面（サーフェス S0–S22）単位のチェックリスト表**（ID / サーフェス / 要件 / 状態 / 完了）に展開する。
- モデルには**1 ターン 1 画面**で作業させ、各ターン末尾に **カバレッジ表（ID → 済/未/理由）**を出させる。スコープ内の未対応 ID を残したままターンを終えるのを禁止する。
- 到達順序: **Home / タスクセンター（§C item 129）を最初**に作る（最大の乖離）。

### 6.2 画面
- 未作成/薄い主要画面: Home/タスクセンター、S5 Changes（差分ビューア）、S6 Files/Editor、S8 Browser/Preview、S9 Activity/Tasks、S13–S20 各種管理。
- 各画面: §4.1（見た目・2 パス）＋ §4.2（フロー/状態/IA）→ §4.4 実測 → §5.8 独立レビュー。

### 6.3 mock の役割
- mock は**要素の配置確認のみ**。見た目・命名の正本ではない（新デザインは Sonnet が作る）。

---

## 7. 出典（取得日 2026-10-14）

- Anthropic, *Prompt engineering overview*, https://platform.claude.com/docs/en/build-with-claude/prompt-engineering/overview
- Anthropic, *Prompting best practices*, https://platform.claude.com/docs/en/build-with-claude/prompt-engineering/claude-prompting-best-practices
- Anthropic, *Prompting Claude Sonnet 5*（§Design and frontend defaults）, https://platform.claude.com/docs/en/build-with-claude/prompt-engineering/prompting-claude-sonnet-5
- Anthropic, *Prompting Claude Sonnet 5.5*, https://platform.claude.com/docs/en/build-with-claude/prompt-engineering/prompting-claude-sonnet-5-5
- Anthropic, *Best practices for prompt engineering for 2026*（claude.com blog, 2025-11-10）, https://claude.com/blog/best-practices-for-prompt-engineering
- Anthropic, *frontend-design skill*, https://github.com/anthropics/claude-code/blob/main/plugins/frontend-design/skills/frontend-design/SKILL.md
- OpenAI, *GPT-5 prompting guide*（cookbook, archived）, https://cookbook.openai.com/examples/gpt-5/gpt-5_prompting_guide

未取得: Google Gemini *Prompting strategies*（transport error）、Vercel v0 *prompting*（404）。必要時に再取得する。
