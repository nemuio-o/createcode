# CreateCode T62 — 監査・管理画面（ID104）

作成: 2026-10-12 / 担当: worker C (parallel/c) / 対象: UI

## 目的
- UI 層の追加部品として、`ui` パッケージに **監査/アクティビティの絞り込みと表示**を実装する。
- 台帳 **ID104 監査・管理画面**（planned）。

## Non-goals
- 監査データの収集/永続化（`run` 台帳・`logs` コマンドが担当）、認可、TUI 描画。
- `cmd/createcode` の配線（integrator が `serve.go` にマウント）。

## 変更対象
- `ui/audit.go`（新規）:
  - `AuditEntry{Time,Kind,Session,Detail}` / `AuditLog`。
  - `Add`/`List`（コピー）、`AuditFilter{Kind,Session,Query}`（空は全一致、Query は
    kind/session/detail への大小無視部分一致）、`Filter`。
  - `RenderAudit(entries)` — エスケープ済みの表（空は "No activity"）。
- `ui/ui_test.go`: kind/session/query/複合/空フィルタ、List のコピー性、Render のセル/エスケープ/空。
- `docs/createcode-ui-contract.md`: ID104 を追記。

## Check
- `gofmt -l ui`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 全緑。
- 注: Windows の `core.autocrlf=true` チェックアウトでは既存ファイルが CRLF のため
  `gofmt -l .` が既存ファイルを列挙する（LF 前提の CI では空）。新規 `ui/` は LF で clean。
