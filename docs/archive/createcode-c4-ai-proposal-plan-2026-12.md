# C4：AI の案と利用者の直しを分け、「AI の案に戻す」を足す（計画）

C0（`docs/archive/createcode-c0-api-plan-2026-12.md` 2-3）で形だけ決めたものを作る。

## 1. 何に困っているか

- AI がファイルを書いたあと、利用者が自分のエディタで直すことがある。直しがうまくいかなかったとき、AI が書いた形に戻す手段がない（今あるのは「AI が書く前」に戻す CLI の restore だけ）。
- 差分の確認では、今の中身のうち、どこまでが AI の案で、どこからが利用者の直しかが分からない。

## 2. 今あるもの

- `checkpoints` 表（`internal/checkpoint`）：AI が書く**前**の中身を残す。列は `session_id, path, existed, content, created_at, run_id, operation, workspace_root`。表と列は `checkpoint.New` が `migrate.AddColumn` で足す。
- AI の書き込みは `ws.SetBeforeWriteOp`（`internal/server/serve.go` の実行準備）で前の中身を残す。書いた**後**の中身は残していない。
- `GET /api/v1/files/history`：版の一覧（読むだけ）。`Store.Restore` は CLI からだけ使う。
- `PUT /api/v1/files/content`：`base_etag`（または `If-Match`）付きでファイルを書く。今の画面からは使っていない（外の道具向け）。
- 画面：作業欄の「差分」で、1 ファイルを選ぶとそのファイルの差分（`DiffReview`）が出る。利用者がファイルを直すのは画面の外（自分のエディタ）。

## 3. 決めたこと

### サーバー

1. `checkpoints` に列を足す（足すだけ。消さない・名前を変えない）。
   - `origin TEXT NOT NULL DEFAULT ''`：`agent` / `user` / `restore`。空は古い行（AI の書き込みとみなす）。
   - `after_content BLOB`（NULL 可）：AI が書いた後の中身。
   - `after_state INTEGER NOT NULL DEFAULT 0`：書いた後の状態。0＝残していない（古い行・書き込みの失敗・後の中身を残さない道具）、1＝書いた（中身は `after_content`）、2＝消した、3＝大きすぎて中身を残していない。（作る途中で `after_existed` から変えた：0/1 だと「残していない」と「消した」が区別できず、戻すとファイルを消してしまうため。）
2. AI の書き込みで、書いた後の中身も残す。
   - `tool.Workspace` に `SetAfterWriteOp(func(rel string, exists bool, data []byte, operation string))` を足し、書き込みと削除が終わった後に呼ぶ。
   - 実行準備では、直前に `SaveOpAtRoot` で入れた行の `after_content` / `after_state` を埋める（`Store.SetAfter(ctx, id, exists, data)`）。`SaveOpAtRoot` は入れた行の ID を返す版（`SaveOpAtRootID`）を足して使う。
   - 1 ファイル 1 MiB（`MaxAfterBytes = 1 << 20`）を超える中身は残さない（`after_content` は NULL のまま）。そのファイルは「AI の案に戻す」を出さず、理由（大きすぎる）を返す。
3. `PUT /api/v1/files/content` で書いたときは、前の中身を `origin='user'` の行として残す（後の中身も同じ上限で残す）。
4. `Store.Restore` が残す「戻す前の行」には `origin='restore'` を付ける。
5. `GET /api/v1/files/history` の項目に `origin` を足す。さらに応答の外側に `proposal` を足す：
   ```json
   {"items":[...],"proposal":{"available":true,"index":3,"run_id":"...","created_at":0,"matches_current":false,"reason":""}}
   ```
   - そのパスで `origin` が `agent`（または空）かつ `after_content` のある最新の行を「AI の最後の案」とする。
   - `matches_current`：今の中身が AI の案と同じか。
   - `available=false` のときの `reason`：`none`（AI が書いていない）/ `too_large`（上限を超えた）/ `legacy`（後の中身を残す前の行）。
   - `etag`：今のファイルの ETag（戻すときに渡す）。
6. `POST /api/v1/files/history/restore` を足す。
   - 体：`{"path":"...","target":"proposal","expected_etag":"..."}`（`expected_etag` は必須。`target` は今は `proposal` だけ）。
   - 今のファイルの ETag が違えば 409（今の ETag を返す）。案がなければ 404、大きすぎれば 422。
   - 戻す前の中身を `origin='restore'` の行として残してから、同じフォルダの一時ファイル → 名前の付け替えで書く（`Store.Restore` と同じ書き方）。
   - 権限・セッションの確かめは `GET /api/v1/files/history` と同じ `requireWorkspaceSession` を使う。認証の並び・スコープ・持ち主の確かめには触らない。
7. OpenAPI（`openapi-gen`）と Go のテストを足す：後の中身が残る、1 MiB を超えると残らない、`origin` が付く、`proposal` の判定、restore の 409 / 404 / 成功と、戻した後の履歴に `restore` 行があること。

### 画面

- 作業欄の「差分」で 1 ファイルを選んでいるとき、ファイルの見出しの行（ファイルのタブの下）に、`GET /files/history?path=...&limit=1` の `proposal` を読んで次を出す：
  - `available && !matches_current`：「AI の案と違います（あなたの直しがあります）」と「AI の案に戻す」ボタン。
  - ボタンを押すとその場で確かめる（`window.confirm` は使わない）：「今の中身を AI の案に置き換えます。今の中身は履歴に残ります。」と「戻す」「やめる」。
  - 戻したら「AI の案に戻しました」と出し、差分を読み直す。409 なら「ファイルが変わりました。読み直してからもう一度」と出して `proposal` を読み直す。
  - `matches_current` や `available=false`（`none`）のときは何も出さない。`too_large` のときだけ「大きいファイルなので AI の案に戻せません」と 1 行出す。
- 文字は `t(en, ja)` を通す。色は状態のトークン、余白は spacing のトークン。フォーカスは `:focus-visible`。

## 4. 作らないもの

- 行ごとの出どころの色分け（AI の行・利用者の行）。後の中身があればできるが、差分の見た目を大きく変えるので今回はしない。
- 任意の版に戻す画面（CLI にある）。

## 5. 確かめ方

- `go build ./...`、`go vet`、`go test ./internal/checkpoint/... ./internal/tool/... ./internal/server/...`。
- 画面のテスト（`ProposalBar.test.tsx`）。
- 実際に：偽のモデルでファイルを書かせる → テスト用のフォルダのそのファイルを手で直す → 差分で「AI の案に戻す」が出る → 戻す → 中身が AI の案になり、ボタンが消える。1280×720 と 375×812、明るい・暗い。
