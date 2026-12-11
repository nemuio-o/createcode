# RM-P3: 診断 API（バックエンド）

日付: 2026-10-24 / branch: `unit/diag` / base: `6618b21`

## 目的

`doctor` のチェック結果を再利用可能な `internal/diagnostics` に集約し、CLI（`createcode doctor --json`）と
HTTP API（`GET /api/v1/diagnostics`）で同じ `Report` を返せるようにする。UI と `desktop/**` は変更しない。

## 変更ファイル

- `internal/diagnostics/diagnostics.go`（新規）: `Report` / `Version` / `Check` / `Probe`、5 秒/項目・20 秒全体の収集、`FormatText`
- `internal/diagnostics/checks.go`（新規）: 既定チェック 10 項目
- `internal/diagnostics/disk_windows.go`（新規）: `GetDiskFreeSpaceEx` による空き容量
- `internal/diagnostics/disk_other.go`（新規）: `Statfs` による空き容量（Windows 以外）
- `internal/diagnostics/diagnostics_test.go`（新規）: ok/warn、タイムアウト、秘密非漏洩、JSON スキーマ、各チェック
- `cmd/createcode/diagnostics.go`（新規）: CLI / serve 共通の収集オプション
- `cmd/createcode/serve_diagnostics.go`（新規）: `GET /api/v1/diagnostics`（`?format=text` 対応）
- `cmd/createcode/serve_diagnostics_test.go`（新規）: JSON、text、read スコープ認可、秘密非漏洩
- `cmd/createcode/doctor_test.go`（新規）: `doctor --json` のスキーマ、マスク、既存 human 出力の維持
- `cmd/createcode/main.go`: `doctor` に `--json` / `--cwd` を追加（引数なしの human 出力は維持）
- `cmd/createcode/serve_lifecycle.go`: diagnostics ルート登録
- `internal/apiroutes/routes.go`: ルート表へ `GET /api/v1/diagnostics` を追加
- `cmd/openapi-gen/main.go`: diagnostics 操作の summary / `format` パラメータ
- `docs/openapi.json`: 再生成（152 paths / 188 operations）

## コマンドと結果

- `gofmt -l <変更ファイル>` -> 出力なし
- `go vet ./...` -> 出力なし（終了コード 0）
- `go test ./internal/diagnostics -count=1 -timeout=120s` -> `ok ... 1.210s`
- `go test ./cmd/createcode -run 'TestDoctor|TestDiagnostics' -count=1 -timeout=300s` -> `ok ... 3.779s`
- `go test ./cmd/createcode -run 'TestOpenAPI|TestRouteTable' -count=1 -timeout=300s` -> `ok ... 2.055s`
- `go test ./cmd/createcode -count=1 -timeout=900s` -> `ok ... 190.235s`
- `go run ./cmd/openapi-gen` -> `wrote docs/openapi.json (152 paths, 188 operations)`
- `go run ./cmd/createcode doctor --json`（HOME / SECRETS を一時ディレクトリへ隔離、キー未設定）-> JSON を出力し終了コード 0。`config` / `credentials` は warn、`workspace` / `git` / `go` は ok
- 新規・変更ファイルの CRLF/BOM: すべて CR=0・BOM なし

## チェック項目一覧と判定

| id | name | ok | warn | fail |
| --- | --- | --- | --- | --- |
| config | Configuration files | 設定ファイルが 1 つ以上あり読める | 未作成、読めない、ディレクトリ、Unix で group/other に公開 | なし |
| credentials | Credential store | 値の個数のみ報告（値は出さない） | 未作成、空、読めない、不正 JSON、Unix で権限が緩い | なし |
| workspace | Workspace writability | 一時ファイルの作成・削除に成功 | 作成後の削除に失敗 | 作成に失敗（書込不可） |
| git | Git | `git --version` 成功 | PATH に無い / バージョン取得失敗 | なし |
| go | Go toolchain | `go version` 成功 | PATH に無い / バージョン取得失敗 | なし |
| node | Node.js | `node --version` 成功 | PATH に無い / バージョン取得失敗 | なし |
| provider | Provider configuration | API キーがあり `****xxxx` でマスク表示 | API キー未設定 | なし |
| disk | Disk space | 空き 500 MB 以上 | 空き 500 MB 未満 / 取得不能 | なし |
| logs | Log size | ログなし、または合計 50 MB 以下 | 合計 50 MB 超 / 読めない | なし |
| port | Port availability | loopback bind 成功、設定済み dev port を bind 可能 | bind 不可 / 設定済み port が使用中 | なし |

- 収集不能（タイムアウト、panic、キャンセル）は `warn` とし、`fail` は「チェックは完了したが実際に問題がある」場合だけに限定した。
- 秘密: credential store は個数のみ、provider キーは `config.MaskSecret`、secrets.json の内容は読んでも出力しない。テストでダミーキーが JSON 全体に現れないことを検証。
- 認可: 既存 middleware の GET=read スコープをそのまま使用。read トークンは 200、write のみは 403 `insufficient_scope`、未認証は 401。
- `port` は自プロセスからの bind 可否だけを見る。他プロセスの列挙・kill は行わない。

## 未実装

- `fail` を返すチェックは workspace 書込不可の 1 系統のみ。ネットワーク到達性や DB 整合性の深い検査は含まない。
- port チェックは設定済み dev port のみ。serve の実リスナーや任意ポートのスキャンは対象外。
- ログは `.createcode-devserver.log` と `.createcode/serve.log` のみ。
- OpenAPI の diagnostics レスポンスは汎用 object（専用 schema 未定義）。
- `doctor` の human 出力は従来どおりで、`internal/diagnostics` の結果は `--json` のみ。

## 次の一手

- diagnostics のレスポンス専用 OpenAPI schema（Report / Check / Version）を追加する。
- プロバイダ到達性チェックを明示的な opt-in（`?network=1` など）で追加する。
- DB / run ledger / 設定値の整合性チェックを追加し、fail 条件を増やす。
- serve の実リスナーポートを diagnostics に渡し、自プロセスの listen 状態を直接報告する。
