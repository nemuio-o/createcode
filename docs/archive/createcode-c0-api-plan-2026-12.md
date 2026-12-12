# C0：確かでない出力・選ぶボタンの確認・AI の案・やり直しの API 計画（2026-12-09）

デザインの見直しの段6（[ロードマップ](../createcode-design-overhaul-roadmap-2026-12.md)）の API の計画。利用者は「C0 の API の計画書も自分で決めて進める」と決めた（2026-12-08）ので、ここで決めて進める。

## 1. 今あるもの（調べた結果）

| 項目 | 今のサーバー | 足りないもの |
|---|---|---|
| 確かでない出力 | 各社の応答に止まった理由（`finish_reason` / `stop_reason`）がある。実行の止まった理由（`stop_reason`：`max-turns`・`nudge-limit`・`error`）は実行の行に残る。道具の結果には `IsError`・`ExitCode` がある | 止まった理由を読む所がない（`agent.go` が捨てる。流れて届く応答の読み取りも捨てる）。メッセージに付ける情報の列がない。道具の失敗は文字の「error: 」だけになる |
| 選択肢つきの質問 | `ask_user` 道具（4 問まで、選択肢・自由入力）。`GET /api/v1/questions`、`POST /api/v1/questions/{id}/answer`。実行は答えが来るまで道具の中で待つ（既定 300 秒） | 保存しない（メモリだけ）。イベントを出さない。一覧に `run_id`・期限がない。画面が無い。並んだ仕事（キュー）の質問は会話が空になる |
| AI の案と利用者の直し | 書き込みの前の中身はチェックポイントに残る（`operation`：write / edit） | 書いた後の中身（AI の案そのもの）を残さない。利用者の保存は何も残らない。出どころの列がない |
| やり直しの可否 | `POST /api/v1/runs/{id}/resume`（回数の上限で止まった実行だけ）。可否は POST の時に初めて決まる | 可否と理由を返さない。画面が推測し、押すと 409 になることがある |

## 2. 決めたこと

### 2-1. 確かでない出力（C1）

- **根拠は、サーバーが事実として知っていることだけにする。** AI に自分の確かさを点数で言わせることはしない（当てにならず、言い回しで変わる）。対数確率は会社によって無いので使わない。
- 理由は次の 3 つ。
  - `truncated`：応答が長さの上限で切れた（`length` / `max_tokens` / `MAX_TOKENS`）。
  - `filtered`：応答が安全の仕組みで止められた（`content_filter` / `SAFETY` / `RECITATION`）。
  - `tool_failed`：この応答の前に、同じ番の道具が失敗した（`IsError`、または終了コードが 0 以外）。応答の本文が失敗を言っていなくても付ける。
- 実行全体の理由（`max-turns`・`nudge-limit`・`error`）は今の `stop_reason` をそのまま使い、新しく作らない。
- **保存：** 会話の DB の移行 17 で `messages.meta TEXT`（JSON、空なら NULL）を足す。
  - 形：`{"finish_reason":"length","uncertain":[{"code":"truncated"}]}`
  - 道具のメッセージには `{"is_error":true,"exit_code":1}` を入れる。
- **API：** `GET /api/v1/sessions/{id}/messages` の各項目に `Meta`（無ければ省く）を足す。足すだけで、今の形は変えない。
- **画面：**
  - 応答の名前の行（`.message-byline`）に「途中で切れた可能性」「止められた」「道具が失敗した後の答え」の印（文字と記号。色だけにしない）を出す。
  - 印の横に確かめる道を 1 つ置く。切れた → 「続きを頼む」（入力欄に下書きを入れるだけで、送らない）。道具の失敗 → 道具の記録を開く。止められた → 説明だけ。
- **偽のモデル：** `TRUNC_PROBE`（`finish_reason: length`）、`FILTER_PROBE`（`content_filter`）を足す。

### 2-2. 選ぶボタンでの確認（C2）

- 新しく作らず、`ask_user` と `/api/v1/questions` を使う。
- **保存：** 会話の DB の移行 18 で `questions` 表を足す。
  - 列：`id, session_id, run_id, questions JSON, status, created_at, expires_at, answers JSON, answered_by, answered_at`
  - 状態：`pending / answered / expired / cancelled`
  - 答えは「状態が pending で期限内」の条件付き更新にし、先に書いた方が勝つ（承認と同じ）。
  - 待っている道具の呼び出しはメモリのまま。サーバーが再起動したら、残った pending を `expired` にする（道具の呼び出しはもう無いため）。
- **イベント：** 質問ができた・答えた・期限切れのときに `question` イベント `{id, status}` を出す（`emitSession`。保存と配信の両方）。
- **一覧：** 項目に `run_id`・`status`・`expires_at` を足す。答えた質問は `?status=answered` で見られるようにする（既定は pending）。
- **問いの形：** `Question` に `multi_select`（既定 false＝1 つだけ選ぶ）を足す。4 問までは変えない。
- **並んだ仕事の質問：** `askContext` でも会話の ID を入れる。今は空で、誰の質問か決まらない。
- **認証は変えない。** 今の経路（`requireScope`・持ち主の確認 `apiSubjectOwnsTemporarySession`）をそのまま使う。新しい道は作らない。
- **画面：**
  - 判断の欄（`DecisionDock`）に 3 つ目の種類「質問」を足す。
  - 1 問ずつ、見出し・問い・選択肢のボタン（説明つき）を出す。自由入力が許されていれば「ほかの答え」の欄を出す。
  - 全部に答えたら「答えを送る」。期限までの残りを出す。
  - キーボードだけで選べるようにする（ボタンと `aria-pressed`）。
- **偽のモデル：** `ASK_PROBE`（2 問、片方は複数選択）を足す。

### 2-3. AI の案と利用者の直し、「AI の案に戻す」（C4、この段では作らない）

- 形だけ決めておく。段6 では作らない（理由：書いた後の中身を全部残すと保存が倍になり、容量の決めごとが要る。C1・C2 より利用者の得が小さい）。
- 決めた形：
  - チェックポイントに `origin`（`agent` / `user` / `restore`）を足す。
  - AI が書いたときは、書いた後の中身も 1 ファイル 1 MiB まで残す。それを超えたら「戻せない」と出す。
  - 利用者の保存（`PUT /api/v1/files/content`）でも `origin: user` の行を残す。
  - `GET /api/v1/files/history` の項目に `origin` を足し、版を戻す `POST /api/v1/files/history/restore`（`expected_etag` 必須）を足す。
  - 「AI の案に戻す」は、差分の確認のファイルの見出しに置く。今の中身が AI の最後の案と違うときだけ出す。
- 計画は AI だけが出し、利用者は判断と直しの依頼をするだけなので、計画には出どころを付けない。

### 2-4. 失敗した手順からのやり直しの可否（C3、小さい）

- **サーバーが返す。** `GET /api/v1/runs/{id}/detail` に `resume` を足す。
  - 形：`{"eligible":bool,"reason":"not_failed|not_turn_limit|open_intents|already_resumed|session_busy|workspace_missing|stopped","resumed_run_id":"..."}`
  - 判断は `AdmitResumeRun` と同じ条件を、書き込まずに確かめる関数にまとめて使う。POST の時の確かめはそのまま残す。
- **画面：** 「続きから再開」は `eligible` のときだけ出す。出さないときは理由を 1 行で出す。止めた実行の一覧（`StoppedRunList`）も同じ値を使う。
- 道具の 1 回ずつのやり直しや、期限切れの承認の頼み直しは作らない（実行をまたぐ副作用があり、決めることが多い）。

## 3. 進め方

| PR | 中身 | 書く人 |
|---|---|---|
| C1 | サーバー：止まった理由を読む、`messages.meta`、偽のモデルの 2 つの合図 → 画面：印と確かめる道 | Go は cmdc（DeepSeek）、画面は Claude |
| C2 | サーバー：`questions` 表・イベント・一覧の項目・`multi_select`・並んだ仕事の会話 ID → 画面：判断の欄の「質問」 | 同上 |
| C3 | サーバー：`resume` の可否 → 画面：ボタンと理由 | 同上 |
| C4 | 作らない（形だけ） | — |

- どの PR も、認証（ミドルウェアの並び・スコープ・持ち主の確認）には触らない。トークンを省ける範囲も変えない。
- 移行は前にだけ進む（`internal/migrate`）。列を足すだけで、消したり名前を変えたりしない。
- 確かめ方：Go のテスト（`go test ./internal/...`）・画面のテスト・偽のモデルで実際に起こしてブラウザで見る。
