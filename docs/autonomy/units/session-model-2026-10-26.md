# セッション別モデル（2026-10-26）

注: 実行ジョブが timeout で commit 前に終了したため、メイン側で検証・記録・コミットした。

## 実装
- 解決順（後勝ち）: 設定既定 → エージェント定義 → **セッションのモデル** → `--model` → `CREATECODE_MODEL`
  （`resolveModelChoice`）。`--model` はセッションへ**保存しない**（その実行だけ）。
- CLI: `createcode model [<sessionID>] [provider/model] [--json]`
  - 引数なし: 解決結果と「どの層で決まったか」を表示
  - モデル指定: セッションへ保存（形式検証あり。形式が正しければ未知IDも許可＝カタログ外を許容）
- serve: `GET/PUT /api/v1/sessions/{id}/model`（`internal/apiroutes` と OpenAPI を更新、161→156 paths 相当を再生成）
- 既存セッション（model 空）は設定既定へフォールバック。

## 変更ファイル
- `cmd/createcode/session_model.go`（新規）, `session_model_resolution_test.go`
- `cmd/createcode/main.go`, `serve.go`, `cmd/openapi-gen/main.go`
- `internal/apiroutes/routes.go`, `docs/openapi.json`

## 検証（メインで実行）
- `go build ./...` 0 / `go vet ./...` 0 / `gofmt -l` 対象ファイル空
- `go test ./cmd/createcode -run 'SessionModel|RouteTable|OpenAPISync'`: ok 3.9s

## 残る制約
- カタログに無いモデルIDは形式のみ検証（プロバイダ側で失敗するまで分からない）
- UI（Astra）の選択UIは未対応
- `cmd/createcode` 全スイートは統合ゲートで実行
