# T31 カスタム実行環境（ID51）実装計画

作成日: 2026-10-12
対象: CreateCode リポジトリ `C:\src\createcode`（branch `review/createcode-current`）

## 目的
ID51「カスタム実行環境」（P1, F5）を実装する。プロジェクト／プロファイル単位で dev サーバーのコマンドとポートを設定（`dev.command` / `dev.port`、env `CREATECODE_DEV_COMMAND` / `CREATECODE_DEV_PORT`）できるようにし、`createcode devserver`（`--serve` / `--preview`）が自動検出より設定値を優先して使う。ローカル検証可能。

## 変更対象ファイル
- `internal/config/config.go` — `Config.DevCommand` / `Config.DevPort`、`ResolveProfileFor` の解決、`portInt`。
- `internal/config/config_test.go` — `TestResolveDevEnvironment`。
- `cmd/createcode/main.go` — `devserverCmd` が `cfg.DevCommand` / `cfg.DevPort` を適用、`init` テンプレに `dev.*` を追記、help 更新。
- `cmd/createcode/devserver_test.go` — 検証経路をハーメティック化（user config 隔離）＋設定反映テスト。
- `docs/archive/createcode-t31-custom-env-plan-2026-10.md`（本ファイル）。

## 仕様
- 解決順（後勝ち）: default < user config < project config < `profile.<name>.<key>` < env。
  - `dev.command`: `CREATECODE_DEV_COMMAND` > `profile.<name>.dev.command` > `dev.command`。
  - `dev.port`: `CREATECODE_DEV_PORT` > `profile.<name>.dev.port` > `dev.port`。1..65535 以外・不正・空は 0。
- `devserverCmd`: `dev.command` があれば `srv.Command` を上書きし（検出由来の `Manager`/`Script` はクリア）、`Source="config:dev.command"`、`ok=true`。`dev.port!=0` なら検出ポートを上書き。CLI `--port` は最後に適用し最優先。
- 優先順位: CLI `--port` > config `dev.port` > 検出ポート。

## 手順
1. `internal/config` に `dev.command`/`dev.port` の解決（`portInt`）を追加。
2. `devserverCmd` で適用、`init` テンプレ・help を更新。
3. テスト追加（config 解決、cmd の設定反映、検証経路のハーメティック化）。
4. Check: `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -timeout 120s -count=1 ./...` 全緑。
5. 独立レビュー → 台帳 ID51 planned→implemented / plan 追記 → コミット → push → CI 確認。

## Check 方法
- 全テスト緑。
- CLI スモーク: 一時プロジェクトの `.createcode/config` に `dev.command`/`dev.port` を書き、`createcode devserver --cwd <dir>` がその command/port を表示（`source: config:dev.command`）。

## Non-goals
- dev サーバー以外（`run` のプロバイダ・ツール）の環境差し替えは対象外。
- ポートの自動探索・競合解決はしない。
