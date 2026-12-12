# T21 プロジェクトごとの実行環境変数管理（ID133）— 計画書

## 目的
プロジェクト（とユーザー）の設定から実行環境変数を解決し、エージェントが起動するシェルコマンド（bash ツール・verify ツール）に注入できるようにする。CLI `env` で確認可能にする。ID133「プロジェクトごとの実行設定・環境変数管理」（P1, F5）。

## 現状
- `internal/tool/bash.go` `RunShell` は `exec.Cmd` で OS シェルを起動、`cmd.Env` 未指定＝プロセス環境を継承のみ。プロジェクト別に環境変数を設定する仕組みが無い。
- T20 で `internal/config` のユーザー/プロジェクト設定のマージ・`config set`/`unset` が利用可能（ID121）。

## 設計
- 設定キー `env.<NAME> = <value>`（T20 の同じ key=value 形式・マージ・検証を再利用）。
  - ユーザー設定・プロジェクト設定のどちらにも書け、プロジェクトが優先（既存マージ通り）。
  - `profile.<name>.env.<NAME>` でプロファイル別上書き（対称性のため）。
- `internal/config` 追加:
  - `ResolveEnvFor(dir, profile) map[string]string` — マージ済み設定から `env.` 前置きを剥がして返す。`profile.<name>.env.<NAME>` があればそちらが優先。
  - `ResolveEnv(dir)` = `ResolveEnvFor(dir, "")`。
- `internal/tool` 追加:
  - `ProjectEnv(dir) map[string]string` — `config.ResolveEnv(dir)`。
  - `RunShellEnv(ctx, dir, command, extra)` — `RunShell` の `extra` 付き版。**プロセス環境が優先**（既に存在するキーは `extra` で上書きしない）。`cmd.Env = プロセス環境 + 未設定キー分の extra`。
  - `RunShell` は `RunShellEnv(ctx, dir, command, nil)` に委譲（既存呼び出し互換）。
  - `BashTool.Run` / `VerifyTool.Run` は `ProjectEnv(t.WS.Root)` を `extra` に渡す。
- CLI: `createcode env [--cwd DIR] [--profile NAME] [--show-secrets]` — 解決済み環境変数を表示（`NAME=value` 1行ずつ、殻は 0 件で何も出さず normal exit）。secret 系キー名（api_key/token/secret/password を含む）は既定で値 `(set)` にマスク、`--show-secrets` で実値表示。usage・help に追記。

## セキュリティ・Compatibility
- プロセス環境優先（`.env` 流儀の慣例に合わせ、シェルの export を上書きしない）→ 既存実行環境を壊さない。
- `env.` ネームスペースは従来の設定キーと衝突しない（他で未使用）。既存テストと後方互換を維持。
- 設定ファイルに `env.SECRET` 等を書くのはユーザー判断。`config` 表示は変わらず、`config set env.api_key X` 等の secret 系キーは確認出力を mask する（T20 レビュー P2 を併修）。
- T20 レビュー P2: 設定ファイル書き出し権限 0644→0o600 に変更（併修）。

## 変更対象ファイル
- `internal/config/config.go`（`ResolveEnvFor`/`ResolveEnv`、書き出し権限 0o600）
- `internal/config/config_test.go`（env 解決テスト）
- `internal/tool/bash.go`（`RunShellEnv` + 委譲、BashTool 注入）
- `internal/tool/verify.go`（VerifyTool 注入）
- `internal/tool/tool_test.go` or 新テスト（注入の実挙動）
- `cmd/createcode/main.go`（`env` コマンド、usage/help）

## 手順
1. config に env 解決API＋テスト。
2. tool に ProjectEnv / RunShellEnv ＋ BashTool・VerifyTool 注入＋テスト。
3. main.go に `env` コマンド＋usage。T20 P2 併修（secret mask・0o600）。
4. Check → 独立レビュー → 台帳/plan 更新 → コミット/push/CI。

## Check
- `gofmt -l .`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 全緑。
- テスト: env 解決（user/project マージ・プレフィックス除去・プロファイル上書き）、bash ツール注入（プロセス優先・設定値注入）、`config set env.X` まで通し。
- CLI スモーク（一時 `CREATECODE_USER_CONFIG` + 一時プロジェクト config）: `createcode env --cwd` に設定値が出る / `config set env.VAR`→`env` に出る / プロセス環境が勝つ。

## 改修（レビュー P1、2026-10-12）
- [P1] 有効プロファイルの配線: `Workspace.Profile` を追加し、`ProjectEnv(ws)` が `ResolveEnvFor(ws.Root, ws.Profile)` を使うよう変更。run / chat / run-due（scheduled）/ serve / 並列サブエージェントの各場所で `ws.Profile = cfg.Profile` を設定、CLI `verify` は `config.ResolveFor(cwd).Profile`（既定プロファイル、env/`profile` キー反映）。これで `--profile` / `CREATECODE_PROFILE` / `profile` キーによる profile スコープ env が実コマンド実行に反映される。検証: `TestBashToolInjectsProfileEnv`（profile 注入・win、無 profile で出ない）、CLI スモーク `verify` が既定=base / CREATECODE_PROFILE=work で work を出力。

## Non-goals
- `.env` ファイルの独自読み込み（`env.` キー方式に統一）。
- 実行のサンドボックス化／隔離（ID52 は別項目・要コンテナ）。
- serve/API への env 伝搬（スコープ外）。
- 注入はエージェントの bash ツール／verify ツールに限定。hooks（PreTool/PostTool）と plugin ツールの子プロセスには注入しない。