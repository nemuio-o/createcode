# GAP-11 監査の本番配線（2026-10-26）

注: 実行ジョブが timeout で commit 前に終了したため、メイン側で検証・記録・コミットした。

## 実装
- `internal/audit`: YAML 仕様の読み込みを追加（`yaml.go`、依存追加なしの限定サブセット。flow/block シーケンス対応）。
- `cmd/createcode/run_audit.go`: 仕様の解決（`--audit <file>` / `--audit-cmd`）、監査イベントの記録、要約/失敗文の生成。
  - 仕様が無い場合は「監査未定義」を警告として扱い、黙って素通りさせない。
- `run`: ゴール完了判定に監査を挿入（不合格なら完了扱いにしない）。
- `serve`: 実行リクエストで `audit` / `auditCmd`（`audit_cmd` も受理）を受け取り、結果をイベントに残す。不正な auditCmd は 400。
- `parallel`: 統合前の品質ゲートに監査結果を接続（親が子の完了を受け入れる条件）。
- `internal/apiroutes` + `docs/openapi.json` を更新（audit 関連フィールド）。

## 変更ファイル
`cmd/createcode/{main.go,serve.go,run_audit.go,parallel_test.go,run_audit_test.go,serve_audit_test.go}`,
`internal/audit/{audit.go,yaml.go,yaml_test.go}`, `internal/apiroutes/routes.go`, `docs/openapi.json`

## 検証（メインで実行）
- `go build ./...` 0 / `go vet ./...` 0 / `gofmt -l` 対象ファイル空
- `go test ./internal/audit`: ok 2.0s
- `go test ./cmd/createcode -run 'Audit|RouteTable|OpenAPISync'`: ok 10.0s

## 残る制約
- YAML は監査仕様の形に限定（一般的な YAML ではない）。複雑な仕様は JSON を使う
- 監査 LLM（別会話でのレビュー）は未実装。現状はコマンド検証型
- `cmd/createcode` 全スイートは統合ゲートで実行
