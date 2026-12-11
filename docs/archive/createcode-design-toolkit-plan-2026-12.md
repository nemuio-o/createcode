# デザイン改善：ツールをどこに使うか（適材適所）— 2026-12-06

**決定（2026-12-06）：案 B（Tailwind v4 + shadcn/ui、部品の中身は Base UI）で作り直す。** 着手は R2 が終わってから（6 章の「R2 との順番」）。D0 から順に進める。

**2026-12-06 に前提を変えた。** 「今の色も今のデザインも、決まったものではない」と言われた。なので、今の色・余白・画面の作りに合わせる、という理由での判断はやめた。ゼロから作るとしたら何を使うか、で考え直した。
- 11 月の色と余白の文書（`docs/createcode-color-system-2026-11.md`・`docs/createcode-spacing-system-2026-11.md`）は、「今こうなっている」という記録として読むだけにする。新しい決まりの元にはしない。
- 守るのは、見た目ではなく使い方の決まり：CLAUDE.md のアクセシビリティ（`:focus-visible`、動きを減らす設定、画面内での確認）、英語の画面の文、絵文字を使わないこと。

## 1. 前提：CreateCode の画面の今

コードを読んで確かめた（`desktop/frontend`、master `ad379db`）。

| 項目 | 今の状態 |
|---|---|
| 土台 | React 19 + Vite。Wails v3 のデスクトップアプリで、Windows では WebView2（Chromium）で動く |
| スタイル | 手書きの CSS（`styles.css` 約 4,500 行）と `tokens.css`。Tailwind は使っていない。**今の色・余白・画面の作りは仮のもの**（作り直してよい） |
| アイコン | `lucide-react` をすでに使っている |
| ダイアログ | HTML の `<dialog>` を 10 か所で使っている |
| ポップアップの位置合わせ | `getBoundingClientRect` で手計算している箇所が 13 ファイル |
| ドラッグで並べ替え | HTML 標準のドラッグを 4 か所（Home のウィジェット、作業ペインのタブ、サイドバー）。キーボードでは並べ替えられない |
| グラフ | Home の小さなグラフを手書きの SVG で描いている（3 ファイル） |
| トースト | なし。結果は画面内の文で出している |
| コマンドメニュー | `QuickSwitcherDialog`（173 行）で、セッションなどへの移動だけ |
| テスト | 部品のテストは `tsx --test` + jsdom。画面の通しの確認は `scripts/ui-e2e` で `playwright-core` を使っている |
| アクセシビリティ | `:focus-visible` と `prefers-reduced-motion` は CSS に入っている。自動の検査（axe）はない |

## 2. 調べたこと

### リンク先

- **note「DESIGN.md」の記事**（2026-12-04）：プロジェクトの直下に `DESIGN.md`（色・文字・角丸・余白・部品の決まり）を置き、AI に「どう見えるべきか」を読ませると、出来上がりの見た目がそろう、という話。
  - 注意点も挙がっている。
    - 他社サイトの DESIGN.md を借りると、ブランド名が出力に漏れることがある。
    - 暗い配色のものが多い。
    - 表・モーダルの背景・入力エラーの状態などは書かれていないことが多い。
    - 2 つの DESIGN.md を混ぜない。
  - 著者自身の比較は、それぞれ 1 回ずつの試行。
- **X の 2 件**（sammyrusso03、ut_codex）：ログインの壁（HTTP 402）で直接は読めなかったが、本文と画像を貼ってもらった（2026-12-06）。
  - 1 件目：AI にデザインを教える**スキル 10 個**の紹介。10 個とも GitHub で実在を確かめた（星の数・ライセンス・最終更新）。判断は 3.2 章。
  - 2 件目：「**ドラッグが気持ちよくなる動き 16 選**」の図（東大Codex研究所）。名前で頼むと狙いが伝わる、という趣旨。CreateCode のどこに当てはまるかは 3.3 章。

### 使った人の意見（主なもの）

| ツール | 使った人の声・最近の動き |
|---|---|
| UI UX Pro Max | 実際に使った人のまとまったレビューは見つからなかった。登録サイトの自動評価は高いが、「本体のファイルが長い」と指摘されている。シェルを動かす権限を持つ。このプロジェクトにはスキルとしてすでに入っている |
| shadcn/ui | Tailwind が前提。Tailwind を使っていない既存のプロジェクトでは、トークンの名前を合わせ直す手間が大きい。「AI が作った画面がみな shadcn + Tailwind の初期値に寄って同じ顔になる」という批判も多い |
| Radix UI | 2025 年に保守が遅くなったという声が多い。今は WorkOS が手を入れている。shadcn/ui は 2026-07 に、新しいプロジェクトの既定を Radix から Base UI（Radix の作者たちの後継）へ変えた。既存の Radix のプロジェクトは、移らなくてよいという意見が多い |
| Tailwind CSS | 既存の大きな CSS に後から足すと、初期化の CSS（Preflight）で見出し・リスト・余白の見た目が崩れやすい。cascade layers で分けて、少しずつ移す必要がある |
| Motion | 全部入りは約 34KB。`LazyMotion` + `m` なら約 5KB。`useReducedMotion` で「動きを減らす」設定に従える |
| Magic UI | 宣伝用のページ向けの動き。「光る枠」「すりガラス」は、AI っぽい見た目の典型として挙げられることが多い。Tailwind が前提 |
| cmdk | 公式に止まったという話はない。ただ、React 19 の対応の issue が開いたままで、「返事が遅いのでフォークした」という人もいる |
| Sonner | 画面の隅に出るトーストは、読み上げソフトに届かないことがある。モーダルを開いている間は読まれない、などの問題が報告されている。大事な知らせは画面内に出すべき、という意見が多い |
| dnd kit | 安定版（`@dnd-kit/core` + `sortable`）は広く使われている。新しい `@dnd-kit/react` はまだベータ。キーボードでの並べ替えと読み上げに対応しているのが強み |
| Recharts | 約 150KB と重め。少ない点数の小さなグラフなら、手書きの SVG で足りるという意見が多い |
| Storybook | v9 で依存が大きく減った。一方で「少人数の速いチームでは手間に見合わない」「誰も見ないなら意味がない」という声がある。軽い代わりに Ladle |
| Playwright | WebView2 のアプリにも `connectOverCDP` でつなげる（Microsoft の公式手順あり）。Wails で使った例は見つからなかった |

（出典は、この文書の最後にまとめた。）

## 3. 適材適所：どこに何を使うか

### 3.0 考え方：順番が先

見た目が決まっていないので、ツールより先に順番を決める。順番を飛ばすと、どのツールを入れても「どこかで見た AI の画面」になる。

1. **何をする画面か**：ユーザーの普段の使い方から目的を並べ、今の画面を一通り歩いて、どこで何をしているかを書き出す。
2. **画面の組み立て**：どこに何を置くかを、色を付けずに線だけで決める（Home をスクロールなしで収める、など）。
3. **見た目の方向**：違う方向を 3 つ、実際の Home と会話の画面で試作して、選んでもらう。
4. **`DESIGN.md`**：選んだ方向を、色・文字・角丸・面・密度・動き・状態の決まりとして書き、固定する。
5. **作る**：部品の層の上に、画面ごとに作り直す。
6. **点検**：毎回、自動の検査と「AI っぽさ」の点検をかける。

### 3.1 17 個のツール

判定：**使う**＝入れる。**一部に使う**＝決めた場所だけ。**使わない**＝入れない（理由つき）。「前回」は、今の見た目を残す前提での判定。

| # | ツール | 判定 | 前回 | 使う場所 | 理由 |
|---|---|---|---|---|---|
| 01 | UI UX Pro Max | **使う**（作業の道具） | 一部 | 3.0 の 3：方向の候補を出す | 「Developer Tool / IDE」の分類で、配色・書体の組み合わせ・密度の候補を持っている。React と shadcn/ui 向けの注意もある。候補を出すのに使い、決めるのは試作を見てから |
| 02 | Excalidraw | **使う**（作業の道具） | 使う | 3.0 の 2：画面の組み立て。R2 の新しい画面の流れ | 画面の作りも変えてよくなったので、前より大事になった。手描き風なので、色ではなく置き場所と流れに目が向く |
| 03 | shadcn/ui | **使う**（案 B のとき） | 使わない | 部品のひな形：ボタン、入力、メニュー、選択欄、タブ、ダイアログ、コマンドメニュー、表 | 部品のコードがプロジェクトに写されるので、全部書き換えられる。2026-07 から中身が Base UI になった。**初期の見た目は使わない**（灰色・角丸・影の初期値が「AI の同じ顔」の元）。入れたらすぐ `DESIGN.md` の値で上書きする |
| 04 | Radix UI | **使わない**（Base UI にする） | 一部 | — | ゼロから作るなら、後継で保守が続いている Base UI を選ぶ。shadcn/ui の新しい既定も Base UI |
| 05 | Tailwind CSS | **使う**（案 B のとき） | 使わない | 全部の画面のスタイル | 前回の反対の理由は「4,500 行の CSS と混ぜると崩れる」だった。どうせ作り直すなら、その手間は 1 回で済む。v4 は `@theme` で、`DESIGN.md` の値をそのまま CSS の変数として持てる。AI（DeepSeek・Claude）が一番慣れている書き方なので、下書きのずれが減る。移す間は cascade layers で今の CSS と分ける |
| 06 | Lucide | **使う** | 使う | 全部の画面 | もう使っている。shadcn/ui の既定のアイコンとも同じ。線の太さと大きさは `DESIGN.md` で 1 つにする |
| 07 | Motion | **一部に使う** | 一部 | ドラッグ（3.3 章）、承認の欄やパネルの出入り、計画の手順の変化 | 動きは「状態が変わった」ことを伝えるときだけ。飾りの動きは入れない。`LazyMotion` で軽く入れ、「動きを減らす」設定のときは止める |
| 08 | Magic UI | **使わない** | 使わない | — | 見た目が自由になっても理由は変わらない。光る枠・すりガラス・流れる文字は、宣伝ページの飾りで、AI っぽい見た目の典型 |
| 09 | Floating UI | **一部に使う** | 一部 | `@` メンションの候補（入力中の文字の位置に出す） | メニューやツールチップの位置合わせは Base UI の中で済む。直接使うのは、文字の位置に合わせる所だけ |
| 10 | cmdk | **使う** | 一部 | どこからでも開けるコマンドメニュー（移動と操作：会話の圧縮、Plan の承認、設定を開くなど） | shadcn/ui の Command の中身が cmdk なので、自然に入る。React 19 の対応は入れる前に確かめる |
| 11 | Sonner | **一部に使う** | 一部 | 消えてよい軽い知らせだけ（「コピーした」、別の画面にいる間に実行が終わった） | shadcn/ui の通知の中身も Sonner。承認・エラー・確認は、今どおり画面内に出す（読み上げの問題と、CLAUDE.md の決まりのため） |
| 12 | Embla Carousel | **使わない** | 使わない | — | 横にめくって見せる物がない |
| 13 | dnd kit | **使う** | 使う | Home のウィジェット、タブ、サイドバー | キーボードでの並べ替えと読み上げができる。安定版（core + sortable）を使う |
| 14 | Recharts | **使わない**（今は） | 使わない | — | デスクトップのアプリは手元から読み込むので、大きさ（約 150KB）はあまり問題にならない。それでも、今の Home のグラフは点が少なく小さいので、手書きの SVG で足りる。使った量・費用の詳しい画面を作るときは、shadcn/ui の chart（中身が Recharts）を使う |
| 15 | Storybook | **使わない** | 一部 | — | 部品の全部の状態を並べるのは、Jakub の `state-machine`（3.2 章）で、依存を足さずにできる |
| 16 | axe-core | **使う** | 使う | 全部の画面。Playwright の確認の中で動かす | 色の差・ラベルの抜け・役割の誤りを機械で見つける。CI-C に入れる |
| 17 | Playwright | **使う** | 使う | 通しの確認、作り直す前と後の画面の比較、幅 375px と広い画面 | 今の `scripts/ui-e2e` を広げる。作り直す前に、今の全画面の画像を撮っておく |

### 3.2 AI にデザインを教えるスキル 10 個

アプリには入らない。Claude・DeepSeek が作業するときに読む指示書。GitHub で確かめた（2026-12-06）。

| # | スキル | 星・ライセンス・最終更新 | 判定 | 前回 | 使う場所・理由 |
|---|---|---|---|---|---|
| S1 | Hallmark（Nutlope/hallmark） | 6.7 万・MIT・2026-11 | **使う** | 一部（点検だけ） | 見た目が自由になったので、一番役に立つ。**アプリの画面用の決まり**を持っている：テーマから借りるのは色・書体・角丸・面だけで、配置や飾りは借りない。文字の大きさの比は 1.125〜1.2。色は主な操作・選択中・状態にだけ使う。部品の高さは 32〜40px で、押せる範囲は 44px。データを読み込む所には、読み込み中・空・エラー・中身ありの 4 つの状態を描く。3.0 の 3 で方向を 3 つ出すのに使う。選んだら `lock the system` で `DESIGN.md` に書き出す。各段階の終わりの点検（`audit` と `sloplint --scope app`）にも使う |
| S2 | UI UX Pro Max | 15.9 万・MIT・2026-12 | **使う** | 一部 | 3.1 の 01 と同じ。Hallmark の候補と見比べる |
| S3 | Taste Skill（Leonxlnx/taste-skill） | 12.6 万・MIT・2026-12 | **使わない** | 使わない | README に「会社のウェブサイトを作るためのもの」とある。道具のアプリの画面向けではない |
| S4 | Scroll World | 1.2 万・MIT・2026-07 | **使わない** | 使わない | 宣伝ページを 3D で見せるもの |
| S5 | Jakub のスキル（jakubkrehel/skills） | 1.4 万・MIT・2026-11 | **使う** | 使う | アプリの画面向けの細かい決まり。`better-colors`（配色を作ってトークンに名前を付け、色の差を測る）は、前回は使わない予定だったが、色を決め直すので使う。ほかに `better-typography`、`better-motion`、`better-accessibility`、`better-layout`、`interface-review`（PR の差分の点検）、`state-machine`（全部の状態を並べる）、`break`（長い文・多い件数で壊す）。`afk` と `upskill` は使わない |
| S6 | Frontend Slides | 3.4 万・MIT・2026-06 | **使わない**（今は） | 使わない | HTML のスライド用。リリースの紹介資料を作るときに見直す |
| S7 | Diagram Design | 8.0 万・MIT・2026-12 | **一部に使う**（文書だけ） | 一部 | `docs/` の設計図を 1 枚の HTML にする |
| S8 | Archify | 10.4 万・Apache-2.0・2026-12 | **使わない** | 使わない | S7 と役目が重なる |
| S9 | AI Website Cloner | 4.1 万・MIT・2026-12 | **使わない** | 使わない | 他のサイトを写し取るもの。他社の見た目を写さない |
| S10 | Google Stitch Skills | 1.7 万・Apache-2.0・2026-12 | **使わない** | 使わない | Google のサーバーと API キーが必須で、画面の内容が外に送られる。セキュリティの指摘の issue も開いている |

入れ方：入れる前に Claude が `SKILL.md` と付いているスクリプトを全部読む。このプロジェクトだけに入れる（`.claude/skills/`）。入れるのは S1・S5・S7。

### 3.3 ドラッグの 16 の動き（どこに当てはめるか）

CreateCode でドラッグする場所は 4 つある。
- Home のウィジェット：編集中に動かす。大きさを変えるつまみもある。
- 上のタブ：グループにまとめられる。
- 作業ペインのタブ。
- 入力欄へのファイルのドロップ：置ける間は枠の色が変わる。

dnd kit と Motion で作る。どの動きにも、キーボードでの代わり（矢印キーで動かす・読み上げで位置を伝える）を付ける。「動きを減らす」設定のときは、移動の動きを止めて結果だけ出す。

| # | 動き | 判定 | 当てはめる場所 |
|---|---|---|---|
| 01 | カンバン | 見送り | 列で分ける画面がない |
| 02 | 持ち上げ（影と少し浮かせる） | **使う** | Home のウィジェット、タブ |
| 03 | プレースホルダー（元の場所に点線の枠） | **使う** | Home のウィジェット |
| 04 | 挿入位置の線 | **使う** | 上のタブ、作業ペインのタブ |
| 05 | スナップ（近いマス目に吸い付く） | **使う** | Home の格子（D1 で格子を決め直したら、それに合わせる） |
| 06 | ドロップゾーン（置ける所の色が変わる） | **使う** | Home の空きマス、タブのグループ |
| 07 | ファイルドロップ（覆いを出す） | **使う**（今のものを強める） | 入力欄。今は枠の色だけなので、「ここに置くと添付」と文字で出す。画面全体には広げない（作業ペインのファイル一覧と取り合うため） |
| 08 | 元の位置へ戻る | **使う** | Home のウィジェット、タブ（置けない所で離したとき） |
| 09 | 複数選択の移動 | 見送り | まとめて動かす物がない |
| 10 | 自動スクロール | **使う** | タブが多くて横にあふれたとき、サイドバーが長いとき（dnd kit に入っている） |
| 11 | リサイズハンドル | **使う**（今のものを強める） | Home のウィジェット。動かしている間に「4 × 2」のように大きさを出す |
| 12 | 範囲選択 | 見送り | 囲んで選ぶ物がない |
| 13 | ドラッグで削除 | **使わない** | 消すのは取り消しにくい。今どおり「外す」ボタンと、画面内での確認にする |
| 14 | 慣性スクロール | **使わない** | デスクトップでは OS のスクロールに任せる |
| 15 | グループ化（重ねてまとめる） | **後で検討** | 上のタブのグループ。今は右クリックのメニューでまとめる。ドラッグでもまとめられるようにするかは D1 の組み立てで決める |
| 16 | 入れ替え | **一部に使う** | Home のウィジェットのうち、同じ大きさどうしだけ。大きさが違うときは 05 で詰め直す |

DeepSeek に頼むときは、この表の名前（「03 プレースホルダー」など）で指定する。投稿の趣旨どおり、名前で頼むと狙いがずれにくい。

### 全部の画面に共通する土台

1. **新しい `DESIGN.md`**：3.0 の 3 で選んだ方向から作る。今の色・余白の文書は引き継がない。
   - 書くこと：色（役目ごとの名前）、文字（書体・大きさの段・行の高さ）、角丸、面（背景・パネル・浮いた物）、密度（部品の高さ・余白の段）、アイコン、動き、状態（読み込み中・空・エラー・承認待ち）、表、ダイアログ、入力のエラー。
   - 明るい色と暗い色の両方を、最初から決める。
   - 他社の DESIGN.md は借りない。混ぜない。
   - DeepSeek に下書きを頼むときも、このファイルを名前で指定して読ませる。
2. **部品の層**：Base UI（案 B では shadcn/ui のひな形を通して）。HTML 標準で足りる所はそのまま。
3. **Lucide**：アイコンをそろえる。
4. **点検**：axe-core + Playwright（機械）、Hallmark の `audit` + Jakub の `interface-review`（AI っぽさ・崩れ）。

## 4. 画面ごとの割り当て

| 画面 | 使うもの |
|---|---|
| Home（ウィジェット・グラフ） | Excalidraw（スクロールなしで収まる組み立て）、dnd kit とドラッグの動き 02・03・05・06・08・11・16、コンテナクエリ（タイルの幅で中身を変える）、手書きの SVG のグラフ、`state-machine` |
| 会話（入力欄・承認・計画の手順） | Floating UI（`@` の候補）、shadcn/ui のメニュー・選択欄、Motion（承認の欄の出入り）、ドラッグの動き 07、`state-machine`（承認・Plan の承認の状態） |
| R2 の新しい画面 | Excalidraw で流れ → 承認 → 部品の層で作る → `state-machine` と axe で状態 → Playwright |
| 作業ペイン（ファイル・端末・Git・差分） | dnd kit（タブ。ドラッグの動き 02・04・08・10）、shadcn/ui の右クリックのメニュー・ツールチップ |
| 設定 | shadcn/ui の選択欄・タブ・入力、Sonner（「保存した」） |
| どこからでも | cmdk（コマンドメニュー）、Sonner（軽い知らせ） |
| 文書（`docs/`） | Diagram Design |

## 5. 選んでほしいこと：どう作り直すか

3.0 の 1〜4（目的 → 組み立て → 方向 → `DESIGN.md`）は、どの案でも同じ。違うのは、5 の「作る」の土台。

| 案 | 作り方 | 良い点 | 気になる点 |
|---|---|---|---|
| **A：今の CSS を塗り替える** | 今の手書きの CSS と部品のまま、色・文字・余白だけ新しい `DESIGN.md` に合わせる。足りない所だけ Base UI | 一番早い。依存が少ない | 画面の組み立ては変えにくい。メニュー・並べ替え・位置合わせの弱さは残る。4,500 行の CSS も残る |
| **B：Tailwind v4 + shadcn/ui（Base UI）で作り直す**（推奨） | 新しい `DESIGN.md` を Tailwind の `@theme` に入れ、shadcn/ui のひな形を写して上書きし、画面ごとに作り直す | 作り直しの手間を 1 回で済ませ、組み立てごと変えられる。AI が一番慣れた書き方なので、DeepSeek の下書きがそろいやすい。部品の操作性とアクセシビリティは Base UI が持つ。cmdk・Sonner・グラフも同じ系統でそろう | 移す間は 2 つの書き方が混ざる（cascade layers で分ける）。初期の見た目に引っぱられると「AI の同じ顔」になる（`DESIGN.md` で上書きし、Hallmark で点検して防ぐ）。クラス名が長くなる |
| **C：手書きの CSS + Base UI で作り直す** | 新しい `DESIGN.md` を CSS の変数にし、Base UI の上に部品を自分で作り、画面ごとに作り直す | 見た目を一番自由に決められる。Tailwind を覚えなくてよい | 部品を自分で作る量が一番多い。AI の下書きが画面ごとにばらつきやすく、仕上げに時間がかかる |

推奨は B。理由は次の 3 つ。
- 見た目が決まっていないなら、今の CSS を残す理由がない。
- 実装の下書きを DeepSeek に任せる進め方には、AI が一番慣れた土台が合う。
- 「AI っぽさ」は道具そのものからではなく、初期値のまま使うことから来る。新しい `DESIGN.md` と点検で防げる。

## 6. 進め方（案 B のとき）

| 順 | 作業 | 担当 |
|---|---|---|
| D0 | 3.0 の 1：使い方から目的を並べ、今の全画面を歩いて画像を撮る（Playwright）。axe で今の問題の一覧を取る | Claude |
| D1 | 3.0 の 2・3：Excalidraw で組み立て → 承認 → Hallmark と UI UX Pro Max で方向を 3 つ出し、Home と会話の画面で試作 → 選んでもらう | Claude（試作の下書きは DeepSeek） |
| D2 | 3.0 の 4：`DESIGN.md` を書いて固定する（Hallmark の `lock the system`、Jakub の `better-colors` で色の差を確かめる）。Tailwind v4・shadcn/ui（Base UI）を入れ、ひな形を上書きする | 下書きは DeepSeek、仕上げは Claude |
| D3 | 画面ごとに作り直す：Home → 会話 → 作業ペイン → 設定。dnd kit（3.3 章の動きを名前で指定）、cmdk、Sonner、Motion もここで | 下書きは DeepSeek、仕上げは Claude |
| D4 | 古い CSS を消し、全画面を前と後で比べる | Claude |

各段階で、Hallmark の `audit` と Jakub の `interface-review` で差分を点検し、ゴールデンパス・幅 375px・明るい色と暗い色・ほかの画面への影響をブラウザで確かめ、小さい PR にする。

**R2 との順番**：前に決めた「R2 のあとにデザイン」のとおりにする。R2 の新しい画面（Plan の承認など）は、今の見た目のまま、状態がはっきり分かれた部品として作る。D3 で作り直すときに、見た目だけ差し替える。

## 出典

- note：DESIGN.md の記事 https://note.com/yoru_love_lab/n/na97b3ef7d08c
- Radix の保守と Base UI：https://dev.to/mashuktamim/is-your-shadcn-ui-project-at-risk-a-deep-dive-into-radixs-future-45ei 、https://ui.shadcn.com/docs/changelog/2026-07-base-ui-default 、https://www.infoq.com/news/2026/02/baseui-v1-accessible
- shadcn/ui と Tailwind が前提：https://www.github.com/shadcn-ui/ui/discussions/2832 、https://dev.to/thekitbase/how-to-add-shadcnui-to-an-existing-nextjs-template-2ogf
- AI っぽい見た目への批判：https://dev.to/olehvolos/users-can-tell-when-your-ui-was-ai-generated-and-they-dont-like-it-33kn
- Tailwind を既存の CSS に足す：https://tailwindcss.com/docs/upgrade-guide 、https://www.coddykit.com/courses/learn_tailwind_css/coexisting-with-legacy-css-10815774.md
- Motion の大きさ：https://motion.dev/docs/react-reduce-bundle-size
- cmdk：https://issues.ecosyste.ms/hosts/GitHub/repositories/pacocoursey%2Fcmdk/issues
- トーストと読み上げ：https://github.com/Shopify/polaris-react/pull/10406 、https://adrianroselli.com/2020/01/defining-toast-messages.html
- dnd kit：https://github.com/clauderic/dnd-kit 、https://www.pkgpulse.com/guides/dnd-kit-vs-react-beautiful-dnd-vs-pragmatic-drag-drop-2026
- Recharts の大きさ：https://tanstack.com/charts/v1/docs/comparison
- Storybook：https://storybook.js.org/blog/storybook-9/ 、https://spin.atomicobject.com/using-storybook-reconsider/
- Playwright と WebView2：https://playwright.dev/docs/webview2
- UI UX Pro Max：https://github.com/nextlevelbuilder/ui-ux-pro-max-skill 、https://tessl.io/registry/skills/github/nextlevelbuilder/ui-ux-pro-max-skill/ui-ux-pro-max/review
- 追加のスキル 10 個（GitHub で 2026-12-06 に確認）：https://github.com/Nutlope/hallmark 、https://github.com/Leonxlnx/taste-skill 、https://github.com/oso95/scroll-world 、https://github.com/jakubkrehel/skills 、https://github.com/zarazhangrui/frontend-slides 、https://github.com/cathrynlavery/diagram-design 、https://github.com/tt-a1i/archify 、https://github.com/JCodesMore/ai-website-cloner-template 、https://github.com/google-labs-code/stitch-skills
- ドラッグの 16 の動き：東大Codex研究所の図（X の投稿、本文と画像は貼ってもらったもの）
