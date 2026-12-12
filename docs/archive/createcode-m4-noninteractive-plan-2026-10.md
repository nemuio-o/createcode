# CreateCode — M4 slice: non-interactive approvers (drop Auto)

作成: 2026-10-13 / 対象: M4（非対話の承認） / ブランチ: `parallel/a`

## 0. 背景

v3.1 M4: 非対話経路（serve/schedule/subagent/parallel）は deny-unless-allowed + 非同期承認。`--yes` のみ
Auto。従来 subagent/parallel/schedule は `approval.Auto{}`（全許可）だった。

## 1. 変更（`cmd/createcode/main.go`）

- ヘルパ `nonInteractiveApprover(root, backend)`:
  - backend があれば `LoadPolicy(&AsyncApprover{Backend, Timeout: approvalTimeout()}, root)`、
  - 無ければ `LoadPolicy(approval.Deny{}, root)`（**deny-unless-allowed**）。
- 置換: `subAgentRunner`・`runSubagent`（parallel 子）→ backend なし（deny-unless-allowed）、
  `runDueSchedules` → session ストアの `approvalBackend` 付き async。
- serve は前スライスで async 済み。CLI の `--yes`（Auto）経路は不変。

## 2. Non-goals（後続）

- `/ui` cookie 認証、承認の UI。
- M5+（workspace/git/settings 等の EP 群）。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 既存 `cmd/createcode` テスト緑（serve/chat/run-due/parallel の挙動）。
