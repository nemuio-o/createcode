# CreateCode — T58「秘密情報保護（設定ファイルへの鍵保存禁止）」実装計画

作成: 2026-10-12 / リポジトリ: `C:\src\createcode`
対象: 台帳 ID98（秘密情報保護, F0, P0, MVP必須, partial）

## 0. 背景

設計方針は「鍵は env のみ」（`docs/archive/createcode-plan-2026-10.md` §3）。API キーの読み取りは
`CREATECODE_API_KEY`/`COMMANDCODE_API_KEY` の env に限定されているが、`config set`（`SetUserConfig`）は
任意キーを設定ファイルへ書き込めるため、`config set api_key ...` のように秘匿情報を平文ファイルへ
保存できてしまう（ID98 partial）。

## 1. 目的

`internal/config.SetUserConfig` が秘密情報らしきキーを設定ファイルへ保存するのを拒否し、env の利用を
促す。既存の正当なキー（`model`, `budget.tokens`, `env.*` 等）は影響を受けない。

## 2. Non-goals

- `cmd/createcode/main.go` の `config set` 出力文言の調整（integrator 所有）。
- 既存ファイルに既に書かれた秘密の自動削除・検出。
- `unset`（削除）の拒否（削除は安全なため許可）。

## 3. 設計（`internal/config/config.go`）

- `secretConfigKeys`（最後の点区切りセグメント名のセット: `api_key`/`apikey`/`api-key`/`token`/
  `secret`/`password`/`passwd`/`access_key`/`client_secret`）。
- `isSecretConfigKey(key)`: `env.` で始まるキーは除外（プロジェクト env 変数は許可）。最後のセグメントを
  小文字で照合。`budget.tokens`（`tokens`）や `model` は一致しない。
- `updateUserConfig` の **設定（remove=false）** 時のみ、秘密キーを拒否し env 利用を促すエラーを返す。

## 4. 変更対象ファイル

- `internal/config/config.go`
- `internal/config/secret_test.go`（新規）
- 本計画書

## 5. Check

- `gofmt -l .`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...`
- 追加テスト: `TestSetUserConfigRejectsSecrets`（拒否・正当キー許可・ファイルに残らない）/
  `TestSecretConfigKey`（秘密/非秘密の判定）。
- 回帰: `TestSetUserConfigValidation` / `TestEnvThroughSetUserConfig` 緑。
