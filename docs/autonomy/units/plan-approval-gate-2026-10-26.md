# GAP-13 plan 承認ゲート（2026-10-26）

注: 実行ジョブが timeout で commit 前に終了したため、メイン側で検証・記録・コミットした。

## 実装
- **保存**: `session_plans` / `session_plan_events`（migration v9）。版番号付きで状態
  `draft|awaiting_approval|approved|rejected|superseded` を保持。イベントは追記のみ（提出・承認・改訂・却下・失効）。
- **提出**: plan モードの `submit_plan` ツール（既存の `plan_write` はそのまま）。
- **CLI**: `createcode plan <sessionID> [--json]`、`plan approve|revise|reject <sessionID> [--comment]`。
- **serve**: `GET /api/v1/sessions/{id}/plan`、`POST /api/v1/sessions/{id}/plan/decision`
  （`{"decision":"approve|revise|reject","comment":""}`）。二重承認 409 / 未提出 422 / 不正 decision 400。
- **build の fail-closed**: `awaiting_approval` のまま build を実行すると拒否。承認済み plan は
  build のシステムプロンプトへ制約として注入（steps / files の要約、最大 2000 文字）。
  `--force-plan` で明示回避（stderr に警告）。
- 承認後に新しいユーザーメッセージが入ると承認は `superseded`（再提出が必要）。

## 変更ファイル
`cmd/createcode/{plan.go,main.go,serve.go,serve_monitor.go,serve_openapi_schema_test.go}`,
`cmd/openapi-gen/main.go`, `docs/openapi.json`, `internal/session/store.go`,
`internal/agent/mode.go`, `internal/core/registry.go`, `internal/tool/defaults.go`, `internal/apiroutes/routes.go`

## 検証（メインで実行）
- `go build ./...` 0 / `go vet ./...` 0 / `gofmt -l` 対象ファイル空
- `go test ./cmd/createcode -run 'Plan|RouteTable|OpenAPISync'`: ok 7.1s

## 残る制約
- UI（Astra）の承認カードは未実装
- plan の差分表示は CLI のテキストのみ
- `cmd/createcode` 全スイートは統合ゲートで実行
