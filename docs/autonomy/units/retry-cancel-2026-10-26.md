# teapot #152 由来: リトライ待機中の停止

日付: 2026-10-26 / ブランチ: `unit/cancelretry` / 基点: `origin/master`

## 結論

プロバイダ再試行の待機を `time.NewTimer` + `ctx.Done()` の `select` に統一した。
待機中に stop（context cancel）が入ると、次の再試行を待たずに即座に戻る。
429 は rate limit としてタグ付けし、通常の失敗より長い待機を使う。
ストリーミング経路でも context を直接確認し、abort を読み取りエラーに変換しない。

## 該当した待機箇所

`git grep -n "time.Sleep" -- internal` の結果を分類した。

- `internal/agent/agent.go`: プロバイダ再試行は `continue` で即時再試行しており、
  待機用の `time.Sleep` は存在しなかった。単に待機が無いだけでなく、teapot #152 の
  「リトライ中の stop」に相当するバックオフも無かったため、今回ここへ
  context 対応の待機を追加した。
- `internal/bgjob/bgjob.go:699`: `exit.json` の書き込み競合を避ける短い読み取り再試行。
  プロバイダ再試行ではないため対象外。
- `internal/devserver/devserver.go:166`: ポート待ちのポーリング。対象外。
- `internal/githubflow/githubflow.go:597`: ファイルロックの取得待ち。対象外。
- `internal/mcp/mcp.go:328`: MCP 設定用ファイルロックの取得待ち。対象外。
- テスト内の `time.Sleep` はすべて対象外。

## 修正

- `internal/agent/agent.go`
  - 再試行前に `retryBackoff` で待機時間を計算する（1s から倍々、上限 30s。
    rate limit は 5s から開始、上限 30s）。
  - `waitRetry` は `time.NewTimer` と `select { case <-ctx.Done(): ...; case <-timer.C: }`
    を使い、キャンセル時は即座に `ctx.Err()` を返す。
  - キャンセル時のエラーに「再試行回数」と「次回待機秒」を含める
    （例: `retry 1/3 cancelled while waiting 1s for the next attempt: context canceled`）。
  - `%w` で `context.Canceled` を保持するため、既存の `stopReasonForError` は
    従来どおり `cancelled` を記録する。
- `internal/provider/openai.go`
  - `ErrRateLimited` と `statusError` を追加。HTTP 429 を
    `ErrRateLimited` としてラップし、詳細メッセージは保持する。
  - OpenAI 互換クライアントの `Ping` / `ChatWithOptions` で共通利用する。
- `internal/provider/anthropic.go`, `internal/provider/gemini.go`
  - 非 2xx エラーを共通の `statusError` に統一し、429 を同じくタグ付けする。
- `internal/provider/stream.go`
  - 非 2xx を `statusError` に統一。
  - ストリームの読み取りループと終了時に `ctx.Err()` を確認し、
    キャンセルを `context.Canceled` として返す。

## テスト

追加・更新したテスト:

- `internal/agent/agent_test.go`
  - `TestRetryWaitCancelledPromptly`: 通常の再試行待機中に cancel し、
    500ms 以内に `context.Canceled` で戻ること、追加試行が無いこと、
    エラーに `retry 1/3` と次回待機 `1s` が含まれることを確認。
  - `TestRateLimitRetryWaitCancelledPromptly`: `ErrRateLimited` の待機中に
    cancel し、500ms 以内に戻ること、待機が rate limit 用の `5s` であることを確認。
  - 既存の `TestRetriesThenSucceeds` / `TestRetryLimitRespected` /
    `TestRetriesThenFallback` / `TestRetriesZeroKeepsSingleFallback` は
    回帰としてそのまま通過。
- `internal/provider/openai_test.go`
  - `TestChatTagsRateLimitError`: 429 が `ErrRateLimited` として
    `errors.Is` でき、プロバイダ本文も保持されることを確認。
- `internal/provider/stream_test.go`
  - `TestChatStreamCancelReturnsContextError`: ストリーミング中に cancel すると
    `context.Canceled` が返ることを確認。

実行結果:

- `gofmt -l <変更ファイル>`: 空
- `go vet ./...`: 0（出力なし）
- `go test ./internal/agent ./internal/provider -count=1`: 成功
- `go test ./... -count=1 -timeout=1800s`: `internal/githubflow` の
  `TestFileStoreClaimIsExclusiveAcrossInstances` が Windows の一時ロックで
  1 回だけ `Access is denied` となり FAIL。単独再実行では成功した。
  それ以外の全パッケージ（`internal/agent` / `internal/provider` を含む）は成功。
  この失敗は今回の変更とは無関係の既存の間欠失敗として扱う。

## 残る制約

- バックオフは固定スケジュール（jitter なし）。`Retry-After` ヘッダの秒数は
  まだ尊重せず、429 は一律 5s 開始のスケジュールを使う。
- rate limit の分類は HTTP 429 のみ。402/403 による API キーローテーションは
  従来どおり待機なしで即時に行う（停止を妨げる待機ではない）。
- `retries=0`（既定）では再試行待機は発生しないため、既定動作は変わらない。
- ストリーミングは context キャンセルで終了することをテストしたが、
  実運用の UI から `ChatStream` を使う経路自体は今回の対象外。
- ロック取得・ポート待ちなど、プロバイダ再試行以外の `time.Sleep` は
  意図的に変更していない（context を持たない呼び出し元の API 変更を避ける）。
