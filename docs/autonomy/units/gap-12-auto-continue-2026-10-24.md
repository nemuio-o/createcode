# GAP-12 自動継続ナッジ（idle / 上限後）

- 日付: 2026-10-24
- ブランチ: `unit/autocont`
- 対象: createcode-autonomy（Go 1.27 / Windows x64）

## 目的

ターンが完了宣言なしに終わった場合に、同一セッションへ短い継続プロンプトを注入する。従来の自動継続は `--max-turns` と完了コマンド（`--done`）に限られていた。本単位では idle 終了（テキストのみでツール呼び出しなし、完了マーカーなし）を対象に、上限付きのナッジを追加した。

## 変更ファイル

- `internal/agent/agent.go`
  - `SetAutoContinueNudge(enabled, max)` / `SetNudgeObserver` / `NudgeEvents` / `NudgeLimitReached` を追加。
  - テキストのみの応答が `DONE`（大文字小文字無視）または `完了` で始まらず、質問（末尾 `?` / `？`）でもない場合に `IdleNudgePrompt` を 1 回注入する。
  - 連続 nudge の上限（既定 3）に達したら `nudge-limit` で停止し、`NudgeEvent{action:"stopped"}` を発行する。ツール呼び出しがあった場合は連続カウントをリセットする。
  - エラー・キャンセルは nudge 判定より前に return するため nudge しない。ゴールベース自動継続（`done` あり）が優先され、本ナッジは適用しない。
- `internal/core/run.go`
  - `StopNudgeLimit` を追加し、`TurnResult.StopReason` を `RunTurns` の完了理由へ伝播。
- `internal/core/agent.go`
  - `AgentOptions.Nudge` / `NudgeMax` を追加し `NewAgent` から設定。
- `cmd/createcode/main.go`
  - `run --auto-continue`、`CREATECODE_AUTO_CONTINUE=1`（既定 OFF）、`CREATECODE_AUTO_CONTINUE_MAX`（既定 3）。
  - `--done` 指定時は既存ゴールループと二重にならないよう idle ナッジを無効化。
  - nudge を `events` テーブルへ `type=nudge` で保存し、`--json` の `events` 配列へ含める。上限停止時は stderr に 1 行ログを出す。
- `cmd/createcode/serve.go`
  - サーバ経路でも環境変数により有効化し、同じく `type=nudge` を保存する（CLI フラグは run のみ）。
- `internal/agent/auto_continue_test.go`（新規）
  - マーカーあり / なし / 上限 / エラー / 既定 OFF / 質問待ち / ツール進捗によるリセット。
- `cmd/createcode/auto_continue_test.go`（新規）
  - `run --json --auto-continue` のイベント出力と永続化。

## コマンドと結果

作業ツリー `C:\src\cc-nonui\autocont`、2026-10-24。

| コマンド | 終了 | 結果 |
|---|---|---|
| `gofmt -l <変更 8 ファイル>` | 0 | 出力なし |
| `go vet ./...` | 0 | 出力なし |
| `go test ./internal/agent -count=1 -timeout 600s` | 0 | `ok ... 2.886s` |
| `go test ./internal/core -count=1 -timeout 300s` | 0 | `ok ... 2.584s` |
| `go test ./cmd/createcode -run TestRunJSONAutoContinueEvents -count=1 -timeout 900s` | 0 | `ok ... 10.363s` |
| `go test ./cmd/createcode -count=1 -timeout 900s` | 0 | `ok ... 369.197s` |

補足: full package 実行の途中で、既存の時間依存テスト `TestParallelIndependentBuildsPreserveQualityAndReduceElapsedTime` が高負荷時に 2 回失敗した（parallel 2.39s/2.50s vs sequential 2.28s/2.27s）。単独実行では pass（`ok ... 9.673s`、speedup 1.12x）し、最終 full 実行も pass している。本単位の差分は parallel 経路に触れていない。

変更ファイルは LF で保存した（作業ツリーは `core.autocrlf=true` のため、既存ファイルは CRLF のまま gofmt 差分になる。本単位の変更ファイルは gofmt 済みで `gofmt -l` は空）。

## 挙動の確認点

- 完了マーカーは応答先頭のみを見る（`DONE` / `完了しました`）。文中の "done" では停止しない。
- 質問待ちは明示シグナルが無いため、最終非空行が `?` / `？` で終わる場合に限り nudge しないヒューリスティックにした。
- nudge は `a.history` と `NewMessages()` の両方へユーザーメッセージとして残る（セッション再開時も文脈に含まれる）。
- `--json` は既存キーを変えず `events` を追加（`{"type":"nudge","action":"injected|stopped","count":N,"max":M}`）。
- 同一ターンでの二重注入はない（1 回のテキスト応答につき最大 1 回）。

## 未実装 / 既知の限界

- 実プロバイダ・実 UI でのナッジ表示確認。`desktop/**` と UI 受け入れ文書は本単位では未変更。
- `--jsonl` / JSON Schema のイベント契約（v1.1、RV-10 の残り）。
- 質問待ちの判定は末尾記号のみ。承認ダイアログ待ちなど他の待機状態はループ終了条件に存在しない。
- サーバ経路の nudge は永続イベントのみで、稼働中 SSE バスへの即時配信は行っていない。
- nudge 状態は 1 回の `Agent.Run` 内でリセットされる（`--max-turns` の外側ループをまたぐ連続上限は管理しない）。
- `chat` / `parallel` / サブエージェント経路には未配線。

## 次の一手

- `--jsonl` とイベント語彙（`nudge` を含む）の共通化。
- UI で nudge イベントを可視化する導線（別単位）。
- 実プロバイダで「完了宣言なし停止」の再現率と、上限 3 の妥当性を測る。
