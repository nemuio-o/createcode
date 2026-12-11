# auto-continue の文脈とハーネス表示（teapot #136 由来）

- 日付: 2026-10-26
- ブランチ: `unit/nudge`
- 対象: createcode-autonomy（Go 1.27 / Windows x64）

## 目的

自動継続・idle ナッジの文面に `[harness]` の目印と現在のゴールを入れ、
モデルがハーネス由来の指示を自分のタスク本文と混同しないようにする。
連続してナッジする場合は同一文面を繰り返さず、直前のナッジからの差分を 1 行添える。

## 変更ファイル

- `internal/agent/agent.go`
  - `HarnessPrefix` / `HarnessContinuationNoGoal` / `HarnessContinuation(goal, nextStep)` を追加。
  - `SetGoal` / `SetNextStep` を追加。`SetGoal` は 500 rune で切り詰める。
  - idle ナッジとゴールベース自動継続の両方で同じ継続文面を使う。
  - 連続ナッジでは直近ツール結果の要約 1 行、またはツール結果が無い場合の
    `attempt N` 行を追加し、2 回目以降の文面を一意にする。
  - `IdleNudgePrompt` はゴール無しの継続文面（`[harness] ... completion condition.`）に変更。
  - `SetAutoContinue` の `continuation` 引数はソース互換のため残すが、注入文面には使わない。
- `internal/agent/auto_continue_test.go`
  - ゴール有り / 無し、500 rune 切り詰め、todo 行の有無、連続 2 回の文面差分、
    ツール結果要約、既存上限の非回帰を追加/更新。
- `internal/agent/agent_test.go`
  - ゴールベース自動継続の期待文面を新しいハーネス文面へ更新。
- `internal/core/run.go`
  - `ContinuationPrompt` を `agent.HarnessContinuation` に委譲。
- `internal/core/agent.go`
  - `AgentOptions.Goal` / `NextStep` を追加し、`NewAgent` から設定。
- `cmd/createcode/main.go`
  - `run` 経路のエージェントへ `Goal` を渡す。
  - 並列サブエージェントの継続文面をゴール付きハーネス文面へ変更。
- `cmd/createcode/serve.go`
  - serve 経路のエージェントへ `plan.Goal` を渡す。

## 変更前後の文面

変更前（idle ナッジ）:

```text
Continue from where you stopped. Do not ask questions. Finish the remaining work and reply with DONE when it is complete.
```

変更前（ゴールベース自動継続の既定 / serve）:

```text
Continue working toward the completion condition.
The completion condition is not met yet. Continue working toward the objective: <goal>
```

変更後（ゴール有り）:

```text
[harness] Continue working toward the current goal.
Goal: <goal text（500 rune 上限）>
Remaining steps: <次の未完了 todo が分かる場合のみ>
```

変更後（ゴール無し）:

```text
[harness] Continue working toward the completion condition.
```

連続ナッジの 2 回目以降は、上記に次のいずれか 1 行が付く:

```text
Progress since the previous nudge: <直近のツール結果要約>
Progress since the previous nudge: no new tool result (attempt N); take a different concrete action.
```

## 検証

作業ディレクトリ `C:\src\cc-nonui\nudge`、2026-10-26。

| コマンド | 終了 | 結果 |
|---|---|---|
| `gofmt -l <変更ファイル>` | 0 | 出力なし |
| `go vet ./...` | 0 | 出力なし |
| `go test ./internal/agent -count=1` | 0 | `ok ... 3.878s` |
| `go test ./internal/core -count=1` | 0 | `ok ... 2.879s` |
| `go test ./cmd/createcode -count=1 -timeout=1800s` | 0 | `ok ... 474.369s` |

変更ファイルは LF・BOM なしで保存した。`desktop/**` は未変更。

## 残る制約

- リポジトリに todo ストアが無いため、`Remaining steps` は `SetNextStep` を
  呼ぶ経路でのみ出る。今回の配線では未接続（UI / tool / 永続 todo は別単位）。
- 連続ナッジの差分は「直近のツール結果」1 行。ツール結果が無い場合は
  `attempt N` のフォールバック行で文面を一意にする。
- `SetAutoContinue` の `continuation` 引数は互換のため残したが、任意の文面を
  注入する用途は廃止した（仕様上の固定フォーマットを優先）。
- 実プロバイダ / UI 上での表示確認は未実施。
