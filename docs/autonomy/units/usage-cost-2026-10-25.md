# 使用量・コスト表示（2026-10-25）

注: 実行ジョブが commit 前に終了したため、変更内容をメイン側で検証・記録・コミットした。

## 実装
- `internal/usage`: 期間・セッション別の集計（入力/出力トークン、実行回数、不明トークンの分離）。
- `internal/pricing`: `~/.createcode/pricing.json`（USD / 1M tokens）の読込。未定義モデルは `null` と `unknown_pricing`
  （推測値を出さない）。壊れた JSON は「pricing 未構成」として扱い、集計は継続。
- CLI: `createcode usage [--session ID] [--since 7d] [--json]`
- serve: `GET /api/v1/usage`（全体/`?session=`）、既存 `/api/v1/sessions/{id}/usage` にコスト情報を追加（互換維持）。
- `internal/session`: usage 集計クエリを追加（不明トークンを 0 と混ぜない既存方針を維持）。

## 変更ファイル
- `internal/usage/`, `internal/pricing/`（新規）
- `internal/session/store.go`, `cmd/createcode/main.go`, `cmd/createcode/serve.go`, `cmd/createcode/serve_lifecycle.go`
- テスト: `internal/session/usage_test.go`, `cmd/createcode/usage_test.go`, `cmd/createcode/serve_usage_test.go`

## 検証（メインで実行）
- `go build ./...` 0 / `go vet ./...` 0
- `gofmt -l <変更ファイル>` 出力なし
- `go test ./internal/pricing ./internal/usage ./internal/session -run 'Usage|Pricing|Cost'`: ok
- `go test ./cmd/createcode -run 'Usage|Pricing'`: ok 11.6s

## 残る制約
- 価格表は手動管理（自動更新なし）。キャッシュ価格・割引は未対応。
- UI 側の表示は未実装（API のみ）。
- `cmd/createcode` 全スイートは統合ゲートで実行する。
