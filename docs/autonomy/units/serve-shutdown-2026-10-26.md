# serve の停止期限（SIGINT/SIGTERM）

- ブランチ: `unit/shutdown`（base `origin/master`）
- 対象: `cmd/createcode`（serve の停止経路）
- 非対象: `desktop/**`、`internal/bgjob`（挙動変更なし）

## 目的

opencode #58816 相当の「teardown が固まると SIGTERM を無視して停止しない」問題を塞ぐ。`createcode serve` は従来 `srv.Shutdown(context.Background())` を呼んでいたため、ハンドラが固まると停止が無限に待ち、プロセスが残ってポートを掴み続けた。停止要求には期限を設け、期限内に終わらなければ強制切断してプロセスを終了させる。

## 変更ファイル

- `cmd/createcode/serve.go`: シグナル購読に `syscall.SIGTERM` を追加。停止 goroutine を `shutdownServe` に置き換え、停止処理の完了を待ってから `serveCmd` を返すようにした。
- `cmd/createcode/serve_shutdown.go`（新規）: `serveShutdownTimeout`（env 読み取りと 1〜120 秒クランプ）、`shutdownServe`（期限付き `Shutdown` と期限切れ時の `Close` フォールバック）。
- `cmd/createcode/serve_shutdown_test.go`（新規）: 正常停止、固まったハンドラの期限切れ、env の丸め、`Close` の呼び出し回数、非期限エラーの扱い。
- `docs/autonomy/units/serve-shutdown-2026-10-26.md`（新規）: 本記録。

## 停止手順

1. `serve` プロセスへ SIGINT（Ctrl+C / `os.Interrupt`）または SIGTERM を送る。`signal.NotifyContext` が両方を受け、serve の context をキャンセルする。
2. 停止期限は既定 15 秒。`CREATECODE_SHUTDOWN_TIMEOUT`（秒）で上書きでき、1 秒未満は 1 秒、120 秒超は 120 秒に丸める。数値でない値は既定 15 秒に戻す。
3. 期限内は `http.Server.Shutdown` で受付を止め、実行中の HTTP ハンドラの完了を待つ。
4. 期限切れ（または停止 context のキャンセル）時は `http.Server.Close` で接続を強制切断し、stderr に `shutdown forced after Ns` を 1 行出す。正常停止要求なので終了コードは 0 のまま。
5. `Shutdown` が成功した場合は `Close` を呼ばない。`Close` はフォールバック時のみ 1 回。その他の `Shutdown` エラーは stderr にログするだけで、終了コードは変えない。
6. `internal/bgjob` のバックグラウンドジョブは別プロセス（Windows は新しいプロセスグループ、Unix は `Setsid`）として起動されており、serve の停止では止めない。ジョブの停止は従来どおりジョブ API / タイムアウトに任せる。

## 検証

作業ツリー（Windows amd64, Go 1.27.0）で実行。

| コマンド | exit | 要点 |
|---|---|---|
| `gofmt -l cmd/createcode/serve.go cmd/createcode/serve_shutdown.go cmd/createcode/serve_shutdown_test.go` | 0 | 出力なし |
| `go vet ./...` | 0 | 指摘なし |
| `go test ./cmd/createcode -run 'TestServeShutdownTimeoutFromEnv|TestShutdownServe' -count=1 -timeout=300s` | 0 | ok 5.633s |
| `go test ./cmd/createcode -count=1 -timeout=1800s` | 0 | ok 492.296s |
| `git diff --check` | 0 | 空白エラーなし |

テスト内容:

- `TestServeShutdownTimeoutFromEnv`: 既定 15 秒、秒指定、0/負値の 1 秒クランプ、上限 120 秒、不正値の既定フォールバック。
- `TestShutdownServeCompletesWithoutClose`: 正常終了時に `Shutdown` 1 回、`Close` 0 回、stderr なし。
- `TestShutdownServeForcedClosesOnce`: 期限切れ時に `Close` がちょうど 1 回、`shutdown forced after 2s` を出力。
- `TestShutdownServeLogsOtherErrorsWithoutClose`: 期限以外のエラーはログのみで `Close` しない。
- `TestShutdownServeDrainsActiveHandler`: 実行中ハンドラがある間は戻らず、ハンドラ完了後に正常終了する。
- `TestShutdownServeForcesCloseWhenHandlerHangs`: チャネル待ちで固まったハンドラを 2 秒期限で強制切断し、期限後に戻る。

## 残る制約

- 強制 `Close` は HTTP 接続を切るだけで、ハンドラが起動した外部プロセスやエージェントの run を個別にキャンセルしない。プロセス終了時に子プロセスの後始末は OS / 既存の run 管理に委ねる。
- 2 回目以降のシグナルで期限を短縮する仕組みは無い（初回の期限で停止する）。
- Windows では OS が SIGTERM を配送する保証はなく、実運用の停止は Ctrl+C（`os.Interrupt`）が主経路になる。`syscall.SIGTERM` の登録自体はクロスプラットフォームでビルド可能。
- `internal/bgjob` は意図的に停止対象外。serve を落としてもジョブは継続し、状態は `<home>/.createcode/bgjobs` に残る。
- 停止期限は HTTP サーバの drain にのみ適用される。`serveCmd` の defer（terminal manager / DB close）はその後に実行される。
