# GAP-09 子待機（idle park / wait_children）

- ブランチ: `unit/waitch`（base `6a2b00f` = `unit/askuser`）
- 対象: `internal/parallel`（子 registry）、`internal/tool`（ツールと登録）、テスト、本記録
- 非対象: `desktop/**`、`desktop/frontend/**`、UI ドキュメント（未変更）

## 目的

親エージェントが、サブエージェント / parallel run の子の完了を、ターンを浪費せずに待てるようにする。待機はポーリングではなくイベント（チャネル）で行い、タイムアウト時は未完了の子を `running` のまま返してエラーにしない。中断時は待機を解いてエラーで返し、プロセスは落とさない。

## 変更ファイル

- `internal/parallel/children.go`（新規）: `Children`（子 registry）、`ChildState`、`Start` / `Finish` / `Wait`、`StatusRunning`、`NoExitCode`、`ErrUnknownChild`。
- `internal/parallel/children_test.go`（新規）: 全子完了、要求順の保持、タイムアウト、キャンセル、未知 ID、不正な終了状態。
- `internal/tool/wait_children.go`（新規）: `WaitChildrenTool`、`WithChildren` / `ChildrenFromContext`、`ErrWaitChildrenUnavailable`。
- `internal/tool/wait_children_test.go`（新規）: (a) 子なし、(b) 1 子完了、(c) 完了/実行中の混在、(d) タイムアウト、(e) 中断、context 経由の registry、未構成、未知 ID、timeout 検証、既定 / read-only レジストリ登録。
- `internal/tool/defaults.go`: `DefaultRegistry` と `ReadOnlyRegistry` に `wait_children` を追加。
- `docs/autonomy/units/gap-09-wait-children-2026-10-24.md`（新規）: 本記録。

## 実装

- 引数は `{"ids":[...], "timeout_sec":N}`。`ids` 省略時は呼び出し時点で登録されている子すべて。`timeout_sec` は省略 / 0 で 600 秒、上限 3600 秒、負値と 3601 以上はエラー。
- 返り値は `{"children":[{"id","status","exit_code","summary"}, ...]}`。`status` は `running` / `done` / `failed` / `blocked` / `cancelled`（既存 `parallel.Status` に `running` を追加）。`exit_code` はプロセスが走っていない子（blocked など）では `null`。
- 子が 1 つも居ない場合は即 `{"children":[]}`。`ids` を明示して未知の ID を含む場合は `parallel.ErrUnknownChild` を返す。
- 待機は registry の変更チャネルを閉じて作り直すブロードキャストで行う（`internal/parallel` の `Budget` と同じ方式）。`time.Sleep` のループは無く、完了・タイムアウト・ctx 終了のいずれかで目覚める。
- 「子の完了待ちだけが残っている」判定は `Wait` が行う。対象がすべて終端なら待たずに返し、実行中が残る場合だけ park する。
- `wait_children` は 1 回のツール呼び出しの中で待つ。エージェントループのターン数はアシスタントがツール呼び出しなしで応答したときだけ増えるため、待機は auto-continue のターン上限を消費しない。
- 中断は `ctx.Done()` で park を解き、`wait_children aborted: context canceled`（`context.Canceled` を内包）として返す。ツールエラーになるだけでプロセスは落とさない。
- registry は `WithChildren(ctx, ...)` で実行 context に注入する（`AskTool` と同じ方式）。ツールの `Children` フィールドが優先。注入が無い実行モードでは `wait_children is unavailable: no child registry` を返す。
- 外部依存の追加なし。UI 未変更。

## 実行したコマンドと結果

作業ツリー（Windows amd64, Go 1.27）で実行。

| コマンド | exit | 要点 |
|---|---|---|
| `gofmt -l internal/parallel/children.go internal/parallel/children_test.go internal/tool/wait_children.go internal/tool/wait_children_test.go internal/tool/defaults.go` | 0 | 出力なし |
| `go vet ./...` | 0 | 指摘なし |
| `go build ./...` | 0 | ビルド成功 |
| `go test ./internal/parallel -count=1` | 0 | ok 2.881s |
| `go test ./internal/tool -count=1` | 0 | ok 16.150s |
| `go test ./internal/core ./internal/agent -count=1` | 0 | ok 2.777s / 3.465s |
| `go test -race ./internal/parallel -run TestChildren -count=1` | 0 | ok 1.732s |
| `go test -race ./internal/tool -run TestWaitChildren -count=1` | 0 | ok 4.527s |
| `git diff --check` | 0 | 空白エラーなし |

- 新規ファイルの改行は LF、BOM なし。`internal/tool/defaults.go` は Git 管理上 LF（作業ツリーは `core.autocrlf` の影響を受ける）。
- `cmd/createcode` は変更していないため、追加の `go test ./cmd/createcode` は未実行。

## 未実装・既知の問題

- 子を spawn して同じ registry に登録する製品経路は未配線。現状は `WithChildren` を注入したホスト（将来の非同期サブエージェント実行）からのみ利用できる。`task` ツールは同期実行のままで、parallel 実行は親をブロックする。
- 子の `summary` は呼び出し側が渡した文字列をそのまま返す。長さの上限や切り詰めは無い。
- `broadcast` は registry 単位。子が大量に増えると待機中の全員が目覚めるが、対象の終端判定は再スナップショットのみで、ポーリングはしない。
- 永続化は無い。プロセスをまたいだ子（run 台帳の子 run）は対象外で、`internal/run` の `ListChildRuns` とは未連携。

## 次の一手

- 非同期サブエージェント spawn（`task` の async 版など）を追加し、`parallel.NewChildren()` を親の context に `WithChildren` で注入する。spawn 時に `Start(id)`、完了時に `Finish(id, status, exitCode, summary)` を呼ぶ。
- 必要なら `internal/run` の子 run と registry を対応付け、プロセス再起動後の状態は台帳から復元する。
- `summary` の上限や、待機結果をモデルの文脈に載せる際の圧縮を検討する。
