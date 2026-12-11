# CreateCode — M4 slice: AsyncApprover + serve wiring

作成: 2026-10-13 / 対象: M4（非同期承認） / ブランチ: `parallel/a`

## 0. 背景

v3.1 M4: 非対話経路は deny-unless-allowed + 非同期承認。serve は従来 `approval.Auto{}`（全許可）だった。

## 1. 変更

- `internal/approval/async.go`: `ApprovalBackend`（`Request`/`Status`）と `AsyncApprover`（定義済み
  status 定数）。`Approve` は台帳に要求を記録し、`approved` になるまで（または `denied`/`expired`/
  タイムアウト/キャンセルまで）ポーリングして待機。`Timeout`/`Poll` 設定可。
- `cmd/createcode/serve.go`: serve の approver を `LoadPolicy(&AsyncApprover{Backend: approvalBackend{...}},
  ws.Root)` へ。`approvalBackend` は `session.Store` の `approvals` を介し、`CREATECODE_APPROVAL_TIMEOUT`
  （秒・既定 300）で期限を設定。`Status` は期限切れを `expired` として返す。

## 2. Non-goals（後続）

- `main.go` の非対話4経路（schedule/subagent/parallel/subAgentRunner）の `Auto` 廃止と async 化。
- `/ui` cookie 認証。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `approval.TestAsyncApprover{Approved,Denied,Timeout,Cancel}`（fake backend）。
