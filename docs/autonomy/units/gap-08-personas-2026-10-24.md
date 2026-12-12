# GAP-08 サブエージェント personas / 参照 fork

## 目的

task ツールに persona（システムプロンプト・モデル・ツール許可リスト）と親文脈の引き継ぎ（reference / fork）を追加する。既存の `internal/agentdef` の定義形式（front matter + 本文）と、既存の権限機構（read-only レジストリ + approval）を再利用し、UI は変更しない。

## 実装

- `internal/agentdef`: 定義に `tools:`（カンマ／空白区切り）を追加。`Resolve(root, name)` を追加し、プロジェクトファイル > ユーザーファイル > 組み込みの順で解決する。未知の名前は `unknown persona "<name>"` として `ErrNotFound` をラップして返す。
- `internal/tool/task.go`: task 引数に `agent` と `context`（`none` / `reference` / `fork`、既定 `none`）を追加。persona はツール側で解決し、`TaskRequest.Persona` として runner に渡す（未知 persona は runner を呼ばずにエラー）。`reference` / `fork` では親履歴の直近 `ContextMessages` 件（0 のとき既定 20）をスライスごと複製して渡す。
- `internal/tool/tool.go`: `Registry.Only(names)` を追加。許可リストにないツールを除外し、未知の名前は無視する（既存集合を広げない）。
- `internal/core/registry.go`: `TaskRunner` を `func(ctx, tool.TaskRequest)` に変更し、`ParentHistory` / `ContextMessages` を `TaskTool` へ配線。
- `cmd/createcode/main.go`: `subAgentRunner` を `TaskRequest` 対応に変更。`subAgentSetup` で persona の model / system / tools を適用し、`reference` は親履歴を読み取り専用の前置きに変換、`fork` は子エージェントの履歴として複製する。run / chat / schedule の各経路で親エージェントの履歴を供給。
- `cmd/createcode/serve.go`: `/prompt` 経路でも同じ親履歴・persona 配線を行う。

persona の `Mode` / `CWD` は子に適用しない。子は従来どおり read-only レジストリと非対話 approval を使う。

## 変更ファイル

- `internal/agentdef/agentdef.go`
- `internal/agentdef/agentdef_test.go`
- `internal/tool/task.go`
- `internal/tool/task_test.go`（新規）
- `internal/tool/tool.go`
- `internal/core/registry.go`
- `cmd/createcode/main.go`
- `cmd/createcode/serve.go`
- `cmd/createcode/task_persona_test.go`（新規）
- `docs/autonomy/units/gap-08-personas-2026-10-24.md`（本ファイル）

## テスト

- `internal/agentdef`: `tools:` の解析（重複除去）、Resolve の優先順（プロジェクト > ユーザー > 組み込み）、未知 persona のエラー。
- `internal/tool`: 既定 `none` で親履歴を読まないこと、reference / fork の 20 件上限、親履歴のスライス非共有、`context` の不正値、persona 解決と未知 persona で runner を呼ばないこと、`Registry.Only` の絞り込み。
- `cmd/createcode`: 既定の子設定が非回帰であること、persona の model / system / tools 適用、reference の前置きと fork の履歴複製。

## コマンドと結果（2026-10-25、作業ツリー）

```
gofmt -l internal/agentdef/agentdef.go internal/agentdef/agentdef_test.go \
  internal/tool/tool.go internal/tool/task.go internal/tool/task_test.go \
  internal/core/registry.go cmd/createcode/main.go cmd/createcode/serve.go \
  cmd/createcode/task_persona_test.go
```
出力なし。

```
go vet ./...
```
exit 0（VET_OK）。

```
go test ./internal/agentdef ./internal/tool ./internal/core -count=1
```
ok（3 パッケージ）。

```
go test ./cmd/createcode -run TestSubAgentSetup -count=1
```
ok 3.304s。

```
go test ./cmd/createcode -count=1 -timeout=900s
```
ok 351.619s。

```
go test ./... -p 1 -count=1 -timeout=900s
```
全 43 パッケージ ok（`cmd/ci` はテストなし）。この実行の `cmd/createcode` は 396.599s。

## 未実装 / 既知の限界

- `fork` は新しいセッション行を作らない。既存の fork は CLI の export/import 経路で実行中の子エージェントからは使えないため、独立した in-memory 子エージェントへ履歴をコピーしている。子の履歴は永続化されない。
- `reference` は履歴をテキストの前置きとして渡す（子の履歴は空）。`fork` は履歴を子の `SetHistory` に渡す。どちらも直近 N 件の単純な窓で、先頭が tool 結果になる場合の整合（対応する assistant tool_call の補完）はしていない。
- `--context-messages` という CLI フラグは追加していない。件数は `tool.TaskTool.ContextMessages` と `core.RegistryOptions.ContextMessages` で指定でき、既定は 20。
- persona の `Mode` / `CWD` / `Description` は子に反映しない（read-only 固定を維持し、ワークスペースを変更しない）。
- persona のツール名は登録名と完全一致で照合する。プラグイン由来の Claude 形式（`Read` など大文字）との正規化はしていない。
- 実プロバイダでの reference / fork の応答品質、トークン量、HTTP `/tools` の表示（スキーマは動的だが UI 未確認）は未検証。

## 次の一手

- `--context-messages`（または config / env）を追加し、既定 20 と上限を CLI から指定可能にする。
- セッションストアに子セッションを作る fork（履歴の永続化と親子リンク）を実装する。
- tool 結果から始まる窓の補正と、reference / fork のトークン上限・秘匿フィルタを追加する。
- Claude 形式のツール名（大文字）を既存レジストリ名へ解決する正規化を検討する。
