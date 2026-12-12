# GAP-21: 自動更新チェック / 版表示（2026-10-24）

## 目的

配布物の新バージョンを検出して表示できるようにする。ダウンロードと適用は D2 により手動のままとし、本単位は検出・表示だけを扱う。UI は変更しない。

## 変更ファイル

- `internal/update/update.go`（新規）: `Manifest` 取得、semver 風比較、`~/.createcode/update-cache.json` キャッシュ、未構成の扱い。
- `internal/update/update_test.go`（新規）: 新版 / 同一 / 古い / 不正 JSON / タイムアウト / 未構成 / キャッシュヒット / 期限切れキャッシュのオフライン利用 / サイズ上限 / 比較。
- `cmd/createcode/main.go`: `version` に `--check` を追加（1 行表示）。既存の `--json` と通常表示は維持。
- `cmd/createcode/version_test.go`: `version --check` の未構成と更新ありを検証。
- `cmd/createcode/serve_update_check.go`（新規）: `GET /api/v1/update`。
- `cmd/createcode/serve.go`: ルート登録。
- `cmd/createcode/serve_update_check_test.go`（新規）: エンドポイントの未構成 / 更新あり / 405。

### 仕様の実装

- 取得 URL は `CREATECODE_UPDATE_URL`。未設定なら `configured: false` を返し、エラーにしない。
- 比較は `x.y.z[-pre]`（先頭 `v` と `+build` を許容）。`0.0.0-test`・`dev`・3 要素でない版は比較不能。`internal/release.CompareVersions` は changelog 用に数値部分だけを見るため、pre-release と比較不能を扱う本判定では `internal/update.Compare` を別に実装した（既存関数は変更しない）。
- キャッシュ TTL は既定 24h、`CREATECODE_UPDATE_TTL_HOURS` で時間単位に変更（0 は常に再取得）。キャッシュは取得 URL に紐づけ、期限切れでも取得失敗時はキャッシュを返す。同一プロセス内のチェックは直列化する。
- 取得は 10 秒タイムアウト、リダイレクト追従（Go 標準クライアント）、本文 1MiB 上限。
- CLI 表示は「未構成」「最新（版）」「更新あり（版）」「比較不能（現在 / 最新）」の 1 行。
- API は既存の `writeJSON` / `writeProblem` を使い、GET は既存の read スコープで認可される。

## コマンドと結果

作業ツリー（branch `unit/update`、base `1debdf8`）:

- `gofmt -l internal/update/update.go internal/update/update_test.go cmd/createcode/main.go cmd/createcode/version_test.go cmd/createcode/serve.go cmd/createcode/serve_update_check.go cmd/createcode/serve_update_check_test.go` → 出力なし（exit 0）
- `go vet ./...` → 出力なし（exit 0）
- `go build ./...` → 出力なし（exit 0）
- `go test ./internal/update -count=1` → `ok github.com/nemuio-o/createcode/internal/update 2.259s`
- `go test ./cmd/createcode -run "TestVersionOutput|TestUpdateCheckEndpoint" -count=1 -timeout=300s` → `ok github.com/nemuio-o/createcode/cmd/createcode 5.007s`
- `go test ./cmd/createcode -count=1 -timeout=900s` → `ok github.com/nemuio-o/createcode/cmd/createcode 405.143s`
- `go run ./cmd/createcode version --check`（`CREATECODE_UPDATE_URL` 未設定） → `update: 未構成（CREATECODE_UPDATE_URL 未設定）`
- `go run ./cmd/createcode version --json` → `{"version":"dev","commit":"","date":""}`
- `go run ./cmd/createcode version --json --check` → `error: usage: createcode version [--json | --check]`（exit 1）
- 新規ファイルの BOM / CRLF 検査 → すべて `bom=False crlf=False`

テストは `httptest` のみを使い、外部ネットワークへ接続していない。

## 未実装

- ダウンロード・適用・差し替え（D2 により手動。本単位の対象外）。
- sha256 の照合・署名検証（マニフェスト値を保持・表示するだけ）。
- UI（デスクトップ / Web）での更新通知表示（編集禁止のため）。
- 実ネットワーク URL やプロキシ環境での取得確認。
- キャッシュ更新のプロセス間排他（一時ファイル + rename のみ）。

## 次の一手

- 配布マニフェストの公開 URL と JSON 形式（`version` / `url` / `notes` / `publishedAt` / `sha256`）をリリース手順に組み込む。
- ダウンロードと適用を別単位（D2 の手動運用を保ったまま、検証付きの補助コマンドとして）で設計する。
- `version --check` の結果をデスクトップの About / 更新バナーへ出す作業は UI 側の単位で行う。
