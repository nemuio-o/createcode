# CreateCode — T61「コマンド承認（コマンド単位の許可・拒否）」実装計画

作成: 2026-10-12 / リポジトリ: `C:\src\createcode`
対象: 台帳 ID95（コマンド承認, F0, P0, MVP必須, partial）

## 0. 背景

承認はツール単位（`allow`/`deny`）とパス単位（`deny_path`）で制御できるが、シェルコマンド単位の
制御が無い。`bash` については毎回プロンプトするか、ツール全体を allow するかの二択になる
（ID95 partial）。

## 1. 目的

`internal/approval.Policy` にコマンド単位の許可・拒否を追加する。`.createcode/permissions` の
`allow_cmd=` / `deny_cmd=` と env `CREATECODE_ALLOW_CMDS` / `CREATECODE_DENY_CMDS` で、シェル
コマンドの glob（末尾 `*` は前方一致、それ以外は完全一致）を指定できる。deny は allow より優先。

## 2. Non-goals

- `cmd/createcode/main.go` の承認プロンプト文言・対話フロー変更（integrator 所有）。
- コマンドの対話的な「セッション中は許可」状態（本項目は設定ベースのパターン許可まで）。
- シェル解析（パイプ・変数展開の正規化はしない。生の `command` 文字列に照合）。

## 3. 設計（`internal/approval/policy.go`）

- `Policy.allowCMDs` / `denyCMDs`、`argCommand(args)`（`command` 引数を抽出）。
- `MatchCommand(pattern, cmd)`: 末尾 `*` は前方一致、それ以外は完全一致。
- `ParsePolicy`: `allow_cmd=` / `allow_command=` / `deny_cmd=` / `deny_command=` をカンマ区切りで読む
  （コマンドは空白を含むためカンマのみで分割）。
- `LoadPolicy`: env `CREATECODE_ALLOW_CMDS` / `CREATECODE_DENY_CMDS` を追加。
- 判定順: `DeniedCall`（ツール deny → path deny → **command deny**）→ tool allow → **command allow** → base。
  command deny は全ツールの前段チェック（`DeniedCall`）にも入るため迂回不可。
- `DenyCommands()` アクセサ。

## 4. 変更対象ファイル

- `internal/approval/policy.go`
- `internal/approval/command_policy_test.go`（新規）
- 本計画書

## 5. Check

- `gofmt -l .`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...`
- 追加テスト: `TestMatchCommand` / `TestParsePolicyCommands` / `TestApproveCommandAllow` /
  `TestDenyCommandWins` / `TestLoadPolicyCommandsEnv`。
- 回帰: 既存 `approval` テスト（tool allow/deny・deny_path）緑。
