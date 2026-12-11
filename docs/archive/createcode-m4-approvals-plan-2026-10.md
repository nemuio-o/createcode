# CreateCode — M4 slice: persisted approvals + approval endpoints

作成: 2026-10-13 / 対象: M4（承認の永続化） / ブランチ: `parallel/a`

## 0. 背景

v3.1 M4: 承認を永続化し、非対話経路は閉じる。`POST /approvals/{id}/allow-always` は `approvals` に記録し、
`.createcode/permissions` の allow/allow_cmd へ書戻す。

## 1. 変更

- `internal/session/approvals.go`: `CreateApproval`/`GetApproval`/`DecideApproval`（pending かつ未失効のみ
  条件付き UPDATE＝単一コンシューマ・**二重決定拒否**・失効は不可）/`ListApprovals`/`ExpireApprovals`。
- `internal/approval/writer.go`: `AppendPermission(root, key, value)`（既存行/コメント保持・**冪等**・
  temp ファイル＋rename の**atomic replace**）。
- `cmd/createcode/serve.go`: `GET /api/v1/approvals[?status=]` と
  `POST /api/v1/approvals/{id}/{allow|deny|allow-always}`。approvals の POST は **approve scope** を要求
  （`scopeForRequest` を拡張）。決定は 200、二重/失効は 409、不在は 404。allow-always は permissions へ
  書戻し。`approval` イベントを emit。

## 2. Non-goals（後続）

- `AsyncApprover`（実行中の tool call を承認待ちにして解決する経路）と非対話4経路の Auto 廃止。
- `/ui` cookie 認証。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `session.TestApprovalsLifecycle`（二重決定拒否・失効不可・Expire）、
  `approval.TestAppendPermission`（保持・冪等）/`TestAppendPermissionNewFile`、
  `cmd.TestApprovalEndpoints`（approve scope 403・決定 200・二重 409・不在 404・一覧）。
