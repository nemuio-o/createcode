# CreateCode — M0 slice 3: registry construction delegated to `internal/core`

作成: 2026-10-13 / 対象: M0（internal/core 足場） / ブランチ: `parallel/a`

## 0. 背景

M0 slice 1/2 で run 制御とエージェント構築を `internal/core` に集約した。残る実行セットアップの重複は
**ツール registry 構築**（`tool.DefaultRegistry`＋TaskTool＋plugin tools＋read-only 切替）で、CLI run 経路と
`serve.runPromptCore` に同一コードがあった。

## 1. 設計

- 新規 `internal/core/registry.go`: `RegistryOptions{WS, Mode, TaskRunner}` と
  `BuildRegistry(opts) *tool.Registry`。defaults → TaskTool（runner 指定時）→ workspace plugin tools
  （既存名はスキップ）→ `agent.ReadOnly(mode)` なら read-only registry、の順で構築。
- sub-agent runner（cmd ローカル `subAgentRunner`）は `TaskRunner` で注入。plugin/read-only の規則を core に
  一本化し、2 経路の分岐をなくす。

## 2. 変更

- 新規 `internal/core/registry.go`。
- `cmd/createcode/main.go`（runCmd）と `cmd/createcode/serve.go`（`runPromptCore`）の registry 構築を
  `core.BuildRegistry` に置換。serve.go の未使用になった `plugin` import を削除。

## 3. Non-goals（後続）

- 他経路（chat/run-due/parallel、ReadOnly 条件が `!= "build"` などで異なる）の registry 統合は M1。
- API/イベント基盤（M2/M3）。

## 4. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 既存 `cmd/createcode` テスト緑（PR/plugin/chat 等の挙動不変）。
