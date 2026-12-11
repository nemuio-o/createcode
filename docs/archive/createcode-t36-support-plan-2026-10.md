# T36 診断・サポートバンドル出力（ID109）実装計画

作成日: 2026-10-12
対象: CreateCode リポジトリ `C:\src\createcode`（branch `review/createcode-current`）

## 目的
ID109「診断・サポートバンドル出力」（P1, F5, 現状 planned）を implemented にする。`createcode doctor` 相当の診断材料を、秘密値を含めずに 1 ディレクトリへ出力して共有できるようにする（`createcode support-bundle [--cwd DIR] [--out DIR] [--json]`）。ローカルで完全に検証可能。

## 変更対象ファイル
- `cmd/createcode/support.go`（新規）— `supportBundleCmd` と `collectSupport(cwd) ([]supportFile, error)`。
- `cmd/createcode/support_test.go`（新規）— `collectSupport` の内容検証（秘密が混入しない）＋ `supportBundleCmd` の e2e。
- `cmd/createcode/main.go` — dispatch に `case "support-bundle":`、usage/help 追記。
- `docs/archive/createcode-t36-support-plan-2026-10.md`（本ファイル）。

## 仕様
- `createcode support-bundle [--cwd DIR] [--out DIR] [--json]`
  - 出力先: `<out>/createcode-support-<YYYYMMDD-HHMMSS>/`（`--out` 既定はカレント）。既存は上書きしない（タイムスタンプで新規）。
  - 生成ファイル: `README.txt` / `version.txt` / `config.txt` / `database.txt` / `environment.txt`。
  - stdout に生成ディレクトリの絶対パス。`--json` は `{"dir":...,"files":[...]}`。
  - `--out=` 空・未知フラグはエラー。
- **秘密を出力しない**（最重要）:
  - API キーは `api_key: set|not set` のみ（値は出さない）。
  - `env.*` は**キー名のみ**（値は出さない。注記も付す）。
  - 会話内容・ファイル内容は含めない（README に明記）。
- 内容:
  - `version.txt`: `createcode <version>` ＋ `go <runtime.Version()>` ＋ OS/ARCH。
  - `config.txt`: base_url / model / profile / max_concurrency / budget.tokens / budget.steps / dev.command / dev.port / api_key(set/not set) / user_config path(exists|missing) / project_config path(exists|missing) / env keys（ソート済み・値なし）。
  - `database.txt`: DB パス、sessions / messages（`session.Counts`）、runs（`run.ListRuns(ctx,1000)` の件数。1000 のときは `>=1000`。取得不能なら `runs: n/a`）。
  - `environment.txt`: cwd、GOOS/GOARCH、go バージョン、git ブランチ（`github.CurrentBranch`、非リポジトリは `(not a git repo)`）。
  - `README.txt`: 生成時刻と「診断メタデータのみ・秘密/会話/ファイル内容を含まない」旨。

## 手順
1. `support.go`: `collectSupport`（純粋に近い収集、ファイル名→内容）と `supportBundleCmd`（出力・表示）。
2. dispatch・usage/help 更新。
3. テスト（秘密非混入、ファイル生成、`--json`、エラー経路）。
4. Check: `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -timeout 120s -count=1 ./...` 全緑。
5. CLI スモーク: 一時 DB／`CREATECODE_API_KEY` を設定して `support-bundle --out <tmp>` を実行し、`config.txt` に API キー値が無いこと・各ファイル生成を確認。
6. 独立レビュー → 台帳 ID109 planned→implemented / plan 追記 → コミット → push → CI 確認。

## Check 方法
- `go test -timeout 120s -count=1 ./...` 全緑。
- `cmd.TestCollectSupport` が「API キー値がどのファイルにも出ない」「env はキー名のみ」を実データで検証。
- `cmd.TestSupportBundleCmd` が生成ディレクトリとファイル群・`--json` を検証。

## Non-goals
- zip/圧縮・アップロード・外部送信（ディレクトリ出力のみ）。
- 会話・ファイル内容の同梱（診断メタデータのみ）。
- provider へのオンライン疎通（ネットワークは行わない）。
- `doctor` の挙動変更（独立コマンド）。
