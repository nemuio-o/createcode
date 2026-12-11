# T29 実行環境セットアップ（ID50）実装計画

作成日: 2026-10-12
対象: CreateCode リポジトリ `C:\src\createcode`（branch `review/createcode-current`）

## 目的
ID50「実行環境セットアップ」（P0, F5）を実装する。プロジェクトの種別（node/go/python/rust）を検出し、依存関係を準備するセットアップ手順（コマンド）を提示する。`--run --yes` で実際に実行する。ローカルで検証可能（検出＋ドライラン、実行は明示時のみ）。

## 変更対象ファイル
- `internal/setup/setup.go`（新規）— `Step{Name,Command}`、`Detect(dir)`（package.json→`<manager> install`（lockfile で判定）、go.mod→`go mod download`、requirements.txt→`pip install -r requirements.txt`、Cargo.toml→`cargo fetch`）。
- `internal/setup/setup_test.go`（新規）— manager 判定・複数/順序・未検出。
- `internal/devserver/devserver.go` — `Manager(dir)`（lockfile 判定）を公開（setup から再利用）。
- `cmd/createcode/main.go` — dispatch に `case "setup":`、`setupCmd(args)`、usage/help 追記。
- `docs/archive/createcode-t29-setup-plan-2026-10.md`（本ファイル）。

## 仕様（`createcode setup`）
- `--cwd DIR`（既定: カレント）。
- 既定: 検出した手順をドライラン表示（`<name>: <command>`）。未検出は "no setup steps detected"。
- `--json`: 手順を JSON 配列で出力。
- `--run`: 各手順を `internal/tool.RunShellEnv`（プロジェクト env 注入、OS シェル）で `cwd` において実行。
- `--run` に `--yes` が無ければエラー（破壊的・書込み系操作の確認ゲート。`purge`/`pr create` と同規約）。
- 手順失敗時はその手順名を含むエラーで非ゼロ終了。
- 未知フラグ / `--cwd` 値欠落は exit 1。

## 手順
1. `internal/devserver` に `Manager` を公開。
2. `internal/setup` を実装＋テスト。
3. `setupCmd` を main.go に追加、dispatch・usage/help 更新。
4. Check: `gofmt -l .` / `go build ./...` / `go vet ./...` / `go test -count=1 ./...`。
5. CLI スモーク: 一時プロジェクトで ドライラン/`--json`/`--run`（`--yes` 無しでエラー）。
6. 独立レビュー → 台帳 ID50 planned→implemented / plan 追記 → コミット → push → CI 確認。

## Check 方法
- `go test -count=1 ./...` 全緑、setup テスト緑。
- `setup --cwd <tmp>` が手順を表示、`--run` 単独は exit 1、`--run --yes` で実行。