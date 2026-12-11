# 残りのタスクの計画 — 2026-12-04

利用者の指示：「すべてやる。ある程度の性能があればモデルを問わない作業は、cmdc の DeepSeek に渡す」。

## 担当の分け方
| 作業 | 担当 | 理由 |
|---|---|---|
| B1 間隔のトークン化（換算表どおりの置き換え） | DeepSeek | 決まった表に沿った機械的な置き換え |
| B2 16進の色をトークンへ、文字の `--cc-faint` を `--cc-muted` へ | DeepSeek | 同上 |
| B3 本流から引き継いだ ARIA 構造の違反（タブ一覧・設定のカテゴリ） | DeepSeek | 規格どおりに直す作業 |
| C5 登録されていないテスト3件の登録 | DeepSeek | 機械的 |
| C6 表示の絞り込みの保存先を共通の設定へ移す | DeepSeek | 決まった移し替え |
| A5 画面の設定で「保存しました」を伝える | DeepSeek | 小さな機能の追加 |
| A4 タスクのタイルの1行目が欠ける問題 | Claude | 計測とレイアウトの原因の調査が要る |
| 全体のレビュー、前後の画面の比較、axe | Claude | 見た目の判断と確認 |
| C2・C3・C4（古い PR、リモートのブランチ、review/createcode-current） | Claude が一覧を作り、利用者が決める | 削除と方針の決定は取り消せないため |
| D Axe MCP の設定 | 利用者 | 利用者のアカウントが要る |

C1（出所の分からない `cmd/createcode/webapp/`）は、このブランチでは既に存在しないため、作業なし。

## DeepSeek のジョブ（同じファイルを2つのジョブが触らないよう、ファイルで分ける）
1. **styles**：`desktop/frontend/src/styles.css` だけ（B1・B2）
2. **homecss**：`desktop/frontend/src/features/home/*.css`（B1・B2）
3. **othercss**：そのほかの CSS（app・composer・conversationExtras・rewindPreview・model-picker・phase4Settings・settings・environment-setup・workPanes）（B1・B2）
4. **misc**：B3・C5・C6・A5（App.tsx・state.ts・package.json・HomeScreensSettings.tsx など。CSS は触らない）

## 置き換えの決まり
- 間隔：docs/createcode-spacing-system-2026-11.md の 2-1・2-2・3（換算表）。padding・margin・gap だけを置き換え、幅・高さ・文字の大きさは変えない。換算で2つの候補がある値は、近接の原則（内側 ≤ 外側）で選ぶ。
- 色：docs/createcode-color-system-2026-11.md。直書きの16進は、意味が同じトークンに置き換える。ぴったり合うトークンが無い色（グラフの系列の色など）は、tokens.css に意味のある名前で足す（ライト・ダーク両方）。

## 確認
- 置き換えの前と後で、ホーム・会話・設定・作業ペインを 1280×720・2560×1440・375px のライト・ダークで撮り、見比べる。崩れが無いこと。
- axe で、本流と比べた新しい違反が0件。B3 の違反（`aria-required-children`）が消えていること。
- frontend の check・test・build。
- 置き換えの後に残る、刻みに乗らない間隔の値と16進の数を数え、残った理由を書く。
