# CreateCode — M9 slice: audit actor on tool intents

作成: 2026-10-13 / 対象: M9（監査 actor） / ブランチ: `parallel/a`

## 1. 変更

- `internal/run`: `ContextWithActor`/`ActorFromContext` を追加。`Intent` は context の actor を
  `tool_intent.actor`（M1b で追加済み列）へ記録（無ければ空）。
- `cmd/createcode/serve.go`: `actorOf(r)`（認証済み subject、open は空）を追加。sync 実行は
  `run.ContextWithActor(r.Context(), actor)`、async 実行は `runAsync(..., actor, ...)` で context に actor を載せ、
  ツール intent に監査 actor が残る。

## 2. Non-goals

- 監査 actor の UI 表示、`approvals.decided_by` 以外のメタ。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `run.TestIntentRecordsActor`（actor 記録・未設定は空）。
