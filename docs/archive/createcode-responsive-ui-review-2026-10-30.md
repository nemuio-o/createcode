# CreateCode レスポンシブGUI画面レビュー（2026-10-30）

## 実施範囲

ローカルの隔離ブラウザ環境で、ホーム、会話、設定をChromiumで撮影した。画面サイズはCSS px。テスト用CreateCodeサーバー、合成セッション、合成メッセージを使用し、実プロバイダーやユーザーデータには接続していない。Wailsネイティブ画面・WebView2の確認ではない。

| 画面 | 条件 | 枚数 |
|---|---|---:|
| ホーム | 1920×1080、1440×900、1024×768、768×1024、390×844、320×700。サイドバー展開・折りたたみを含む | 9 |
| 会話 | 1920×1080、1440×900で作業パネル幅を変更。1024×768、768×1024、390×844、320×700。サイドバーと作業パネルの表示状態を変更 | 11 |
| 設定 | 1440×900、1024×768、768×1024、390×844、320×700。サイドバー状態とカテゴリを変更 | 6 |

計26枚。各画像と計測データは `work/ui-e2e/2026-10-30/responsive-review/` に保存した。`contact-home.png`、`contact-conversation.png`、`contact-settings.png` は一覧画像。`measurements.json` は画面寸法、領域矩形、スクロール幅、作業パネルの要求幅と実幅を記録する。

## 評価

### P1 — 320px幅ではサイドバー展開時に主要画面が実用困難

`home-320x700.png` ではメイン幅が120pxとなり、ホームのウィジェット名・ボタンラベルが単語の途中で複数行に折れ、カードも縦長の細い列になる。サイドバーを折りたたむとメイン幅は264pxまで増えるが、カードの文言はまだかなり狭い。会話も320px・サイドバー展開時はメイン幅120pxで、タイトルや作成欄の操作が縦に分断される（`conversation-320x700.png`）。

改善案: モバイルでは左サイドバーを幅固定の常設列にせず、初期状態をアイコンレールまたは一時オーバーレイにする。ホームのウィジェットは狭幅でカード内の最小幅と折返しを調整する。

### P1 — 768px幅で会話と作業パネルを並べると会話が崩れる

`conversation-768x1024.png`: 左サイドバー200px、会話288px、作業パネル280px。全体の横スクロールはないが、会話タイトルが一文字ずつ折り返され、本文・コンポーザーの選択欄も縦に詰まる。現在のブレークポイントでは768px時に3列を維持し、作業パネルの幅変更ハンドルは1000px以下で非表示になる。

改善案: タブレット幅では3列を維持せず、作業パネルを閉じた会話表示か、パネルを切り替える表示へ移行する。会話タイトルなどに `overflow-wrap:anywhere` を適用する範囲も見直す。

### P2 — 作業パネル幅の選択値と実際の表示幅が一致しない

計測値では1440px幅で要求値280pxは実幅280px、要求値420pxおよび800pxはどちらも実幅389px。1920px幅で要求値800pxは実幅518px。1024px幅では要求値420pxに対して300px、768px幅では280px。幅の設定値（separatorの `aria-valuenow`）は要求値のまま残るため、画面上の幅とアクセシビリティ値が違う。

原因として確認したCSSは、1440px・1920pxで作業パネル幅を `27vw` 以下に制限し、1200px以下では300px、1000px以下では280pxに固定する。ユーザーが選んだ幅を尊重する設計なのか、画面幅に応じて制限する設計なのかを決め、操作値と実幅の契約を揃える必要がある。

## 問題が見つからなかった範囲

- 26枚すべてで `documentElement.scrollWidth` はviewport幅と一致し、ページ全体の横スクロールはなかった。
- ブラウザの未処理JavaScript例外は0件。
- 設定ダイアログは320px、390px、768px、1024px、1440pxの各画面でviewport内に収まり、モバイル幅ではカテゴリ選択がセレクト表示に切り替わった。
- 1440px以上のホームは階層・主要操作・カードのまとまりが保たれ、サイドバーを畳むとメイン領域が広がる。

## 画像一覧

### ホーム

- `home-1920x1080.png`
- `home-1440x900.png`
- `home-1024x768.png`
- `home-768x1024.png`
- `home-390x844.png`
- `home-390x844-sidebar-collapsed.png`
- `home-320x700.png`
- `home-320x700-sidebar-collapsed.png`
- `home-1440x900-sidebar-collapsed.png`

### 会話

- `conversation-1920x1080-workspace-800.png`
- `conversation-1440x900-workspace-280.png`
- `conversation-1440x900-workspace-420.png`
- `conversation-1440x900-workspace-800.png`
- `conversation-1440x900-sidebar-collapsed.png`
- `conversation-1024x768.png`
- `conversation-768x1024.png`
- `conversation-390x844.png`
- `conversation-390x844-sidebar-collapsed.png`
- `conversation-390x844-workspace-visible.png`
- `conversation-320x700.png`

### 設定

- `settings-1440x900-sidebar-expanded.png`
- `settings-1440x900-sidebar-collapsed.png`
- `settings-1024x768.png`
- `settings-768x1024.png`
- `settings-390x844.png`
- `settings-320x700.png`

## 検証の限界

このレビュー時点の証拠はブラウザ開発画面のレイアウトであり、パッケージ済みWailsのネイティブウィンドウ、WebView2、OSスケーリング、実データ量、実プロバイダー接続は対象外だった。修正と再確認の結果を下に追記する。

## 修正追補 — 2026-10-30

Computer Useで更新後のブラウザ版を操作し、320×700、768×1024、1440×900、1920×1080で確認した。

- 320px: 左サイドバーを初期状態でアイコンレールにし、タイトルバーのハンバーガーから幅280pxの重ね表示に切り替える。ホーム、検索、新しいセクション、プロジェクト範囲、セクション一覧、設定、接続状態がメニュー内で操作でき、閉じると作業画面の幅を確保する。
- 320px: 作業パネルは右側の重ね表示となり、最大幅をviewport内に制限する。会話と作業パネルが固定列幅を奪い合わない。
- 768px: 作業パネルをメイン列と並べず、右側に重ねる。幅の狭い3列レイアウトを解消する。
- 1440px: 作業パネルの保存幅420pxが画面上でも420px。
- 1920px: 幅変更ハンドルのキーボード操作で800pxに設定し、表示幅と `aria-valuenow` がともに800pxになることを確認。
- 320px: 設定ダイアログは横幅に収まり、縦方向にスクロールして全内容へ到達できる。
- ホームのカスタムグリッドはコンテナ幅560px以下で1列に流れるCSSを追加した。今回のブラウザ版はサーバー未接続でホームのウィジェットボードが読み込まれず、この変更の実画面確認は未実施。

更新後のComputer Use画面ではサーバー接続エラーが出ていたため、ホームの実データ、会話履歴、実行中タスクは表示できていない。新しいWailsバイナリはビルドしたが、Computer Useのアプリ起動ポリシーに拒否され、ネイティブWebView2の画面確認はできなかった。この追補の画面確認はViteのブラウザ版に限る。

## 再調査 — 2026-10-30

### 再現と修正

合成セッション `DC-01 and GT-01 native validation` を表示して768×1024で再確認したところ、会話ヘッダーのタイトルが1文字ずつ改行される問題が残っていた。原因はタイトル、モデル表示、プロジェクト関連付け、検索ボタンを1行で並べたまま、狭幅でも各項目を縮めていたこと。

`styles.css` に1000px以下で会話ヘッダーを折り返し、タイトルを全幅の行へ移すルールを追加した。パンくずは1行の省略表示にし、モデル・関連付け・検索は次の行に配置する。760px以下では既存のモバイル表示どおり関連付けとモデルラベルが隠れ、検索はアイコンになる。

ホームの320px確認では対象プロジェクトの選択肢自体は読めたが、追加操作と同じ行に詰める余地があったため、380px以下では対象選択と「Add project」を縦に並べるCSSを追加した。Computer Useで変更後の画面を再確認し、選択欄とボタンが別行で操作できることを確認した。

### 最新コードで確認した画面

| 画面 | 条件 | 結果 |
|---|---|---|
| ホーム | 1280×720、接続済み、サイドバー展開 | タスク・注意・通知・プロジェクト・ニュースを表示。横スクロールなし |
| ホーム | 768×1024 | カードが1列に並び、画面内の縦スクロールで到達できる |
| ホーム | 320×700 | サイドバーはアイコンレール。対象プロジェクト選択と追加ボタンは縦並び。カード領域は縦スクロール |
| 会話 | 768×1024、作業パネルを閉じる | タイトルが一文字折返しにならず、検索などの操作は次の行に収まる |
| 会話 | 390×844 | タイトルは1行で読め、作成欄のモデル等の選択肢は複数行に折り返す |
| 設定 | 320×700 | カテゴリを選ぶセレクトを含め、接続設定ダイアログが縦スクロール可能な画面内に収まる |

Computer Useでこれらの画面を撮影した。ホーム320px、会話768px・390px、設定320pxは各ツール出力に表示された。前回一覧の26枚とは別の再撮影分で、再撮影画像ファイルはリポジトリに保存していない。

### 検証経路の差異と限界

- 先に使っていた `http://127.0.0.1:9148/` は古いハッシュの静的ビルドを配信しており、作業ツリーの変更を反映していなかった。これを最新コードの目視確認に使わない。
- 最新 `frontend/dist` を読むブラウザー検証サーバーを別ポートで起動し、隔離された合成APIに接続して画面を確認した。
- 新規のCSSは `npm run build` と `go build` を通過。再撮影で会話ヘッダー修正を目視確認した。
- 今回はWails/ネイティブWebView2を起動していない。ネイティブ側の最終確認は未実施。

## 追加UI問題調査 — 2026-10-30

### 対象と条件

Computer Useで最新のブラウザー検証ビルドを開き、隔離APIと合成セッションを使ってホーム、ナビゲーション、検索、通知、設定を再確認した。画面幅320×700を中心に、1280×720のホームも確認。実プロバイダーや通常のユーザーデータは使っていない。以下は今回の観測で、修正はまだ行っていない。

### 新たに見つけた問題

| 優先度 | 画面・条件 | 観測 | 根拠・推定原因 |
|---|---|---|---|
| P1 | ホーム / 320px / サイドバーを折りたたむ | サイドバー内の検索欄が50px幅のレールに残り、虫眼鏡アイコンがレール外へはみ出してホーム説明文に重なる。見出し付近が読みにくくなる。 | CSSはレール幅を50pxにする一方、検索欄を隠す・アイコン化する指定がない。検索フィルターボタンの固定34px幅と左右paddingに対し収容幅が足りない。`styles.css` の2621–2627、1675–1718行付近。 |
| P1 | 検索結果 / 320px / 長い作業フォルダ名を含む結果 | 画面下に横スクロールバーが出て、検索結果のタイトル先頭が画面左側で切れて見えない。結果の全体を読むには横方向の移動が必要になる。 | 検索結果の補足に作業フォルダパスをそのまま出す一方、`.search-result small` に折返し指定がない。長いパスが横方向のはみ出しを起こす可能性が高い。スクリーンショットとコードを照合した原因推定。`SearchView.tsx` 229–236行、`styles.css` 655行付近。 |
| P2 | ホーム / 1280px / タスクがない状態 | 同じ「New section」操作が左ナビ、ホーム右上の主要ボタン、Tasksカード内リンクに同時に表示される。操作先が同じためホームに重複したCTAが並ぶ。 | `App.tsx` 1413行、`HomeDashboard.tsx` 72・81行付近。Tasks内リンクは進行中フィルターかつタスクなしの場合に表示。 |
| P2 | 設定 > Models / 320×700 | 56件のモデル表が長い縦一覧になり、各モデルIDとAvailability列が細い幅で複数行に折り返される。対象モデルを探すための一覧内検索・プロバイダーフィルターは見つからず、一覧走査の負担が大きい。 | 画面上のモデル一覧とアクセシビリティツリーを確認。機能エラーではなく、カタログが増えると発見性が落ちる操作性の問題。 |

### 今回問題が見つからなかった範囲

- 320pxのハンバーガーメニューは開閉でき、作業場所、セクション、設定、接続状態が表示された。
- 320×700の設定ダイアログは画面内に収まり、ModelsとMCP and pluginsの内容は縦スクロールで読めた。
- 320pxの通知ポップオーバーはviewport内に収まった。未読0件のため、未読通知を既読化する操作は今回確認していない。

画面はComputer Useで撮影したが、今回の撮影画像は会話のツール出力に表示され、リポジトリファイルとしては保存していない。Wailsネイティブ画面・WebView2は対象外。

## UI issue fixes (2026-10-30)

Implemented follow-up changes in the same worktree:

- The collapsed/mobile navigation now renders the compact search icon rail based on the actual `sidebarOpen` state, so the full-width filter/search row cannot spill outside the 50px rail.
- Search result fields now use content-appropriate layouts: titles keep their beginning and truncate the end; snippets wrap and clamp to three lines; timestamps stay on one line; session labels truncate; project paths default to end-first truncation and can be switched to start-first or wrapping. Full metadata remains available through the result detail title.
- Removed the duplicate New section CTA from the empty Tasks card; the Home primary action and navigation action remain.
- Added model-name/ID search, provider filtering, result counts, and narrower-screen table treatment. Model names truncate at the end; model IDs prioritize the end and expose the full value on hover.

Verification: `npm run build` passed twice after the code edits, including TypeScript checking; `git diff --check` passed. A Computer Use screenshot at a 319px viewport showed the collapsed navigation rail with the search icon contained in the rail and no overlap into the main view. The browser session was disconnected from the CreateCode server, so search-result data modes and the populated model catalog were not visually exercised after this edit. Wails/WebView2 was not checked. The earlier P1/P2 observations above are historical findings; the fixes listed here have not yet been accepted on a populated, isolated synthetic-data browser run.
