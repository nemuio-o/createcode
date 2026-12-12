# GAP-22 オンボーディング（CLI）

- ブランチ: `unit/onboard`（base `6618b21`）
- 対象: `cmd/createcode init`、設定解決、テスト、本記録
- 非対象: `desktop/**`、`desktop/frontend/**`、`docs/createcode-ui-acceptance-2026-10.md`（未変更）

## 目的

初回起動時のセットアップを CLI で完結させる。環境の確認、プロバイダと認証情報の設定、既定モデルの選択、設定が解決できることの確認、完了記録、次の一歩の提示を `createcode init` にまとめる。UI は変更しない。

## 変更ファイル

- `cmd/createcode/init.go`（新規）: `createcode init` の実装。引数解析、環境チェック、プロバイダ / API キー環境変数の保存、モデル選択、`--verify`、完了記録、`--json` レポート。
- `cmd/createcode/init_test.go`（新規）: 非対話の全経路、既存設定の保護と `--force`、`--verify` の成功とタイムアウト、`--json`、完了記録の冪等性、秘密がログ / 状態ファイルに出ないこと。
- `cmd/createcode/main.go`: 旧 `initCmd`（scaffold のみ）を削除し、usage の `init` / `onboard` の説明を更新。
- `internal/config/config.go`: `api_key_env` 設定を解決時に参照し、その環境変数を API キーのフォールバックにする。
- `internal/config/config_test.go`: `api_key_env` 経由の API キー解決テストを追加。
- `docs/autonomy/units/gap-22-onboarding-2026-10-24.md`（新規）: 本記録。

## 実装

- `createcode init [--cwd DIR] [--provider NAME] [--api-key-env ENV] [--model NAME] [--yes] [--force] [--verify] [--json]`
- 環境チェックはローカルのみ。`go` / `node` / `git` の `exec.LookPath`、ワークスペースの書き込み可否、ユーザ設定・プロジェクト設定・資格情報・完了記録の有無を表示する。ツールが無くても失敗にはしない。
- プロバイダ設定は `--provider` と `--api-key-env`（環境変数名）だけを受け、`--api-key-env` が指す環境変数の値を既存の `config.SetSecret`（`createcode auth set` と同じ保存先・ACL）へ保存する。キー値を受け取るフラグは追加していない。
- `--api-key-env` 省略時はプロバイダから既定名を選ぶ（`commandcode` → `CREATECODE_API_KEY`、`anthropic` → `ANTHROPIC_API_KEY`、`openai` → `OPENAI_API_KEY`、`gemini` → `GEMINI_API_KEY`）。保存した `api_key_env` は `config.ResolveProfileFor` が読み、`CREATECODE_API_KEY` / `COMMANDCODE_API_KEY` が無い場合のフォールバックにする。
- モデルは `--model`（非対話）または TTY 時の番号選択。表示する一覧は既存の `internal/model` カタログ。`--model` はカタログ名 / ID を既存の `resolveModelID` で正規化する。
- 既存のユーザ / プロジェクト設定は上書きしない。差分がある場合は stderr に「既存値を維持、提案値、`--force` で置換」を出す。`--force` のときだけユーザ設定を書き換える。プロジェクト設定は読み取り専用として扱う。
- 既存の資格情報も `--force` が無ければ保持する。
- `--verify` 指定時だけ `provider.New(...).Ping` で実 API（`/models`）を呼ぶ。タイムアウトは 10 秒。失敗時は完了記録を書かない。未指定時は設定が解決できることだけを確認する（ネットワークなし）。
- `.createcode/config` と `.createcode/verify` は既存の `ensureScaffold` で作成し、既存ファイルは上書きしない。
- 完了記録は `~/.createcode/onboarding.json`（`CREATECODE_USER_CONFIG` の隣、`CREATECODE_ONBOARDING` で上書き可）。`schema_version` / `completed_at` / `provider` / `model` / `api_key_env` / `verified` のみを保存し、一時ファイルからの rename で書く。完了済みの再実行は短い案内だけを出し、記録を書き換えない（`--force` で再実行可）。
- 完了時と再実行時の「次の一歩」は `run` / `serve` / `doctor` の 3 行。
- `--json` は秘密を含まないレポート（環境、作成物、設定、次の一歩、検証結果、状態パス）を返す。

## コマンドと結果

作業ツリー（Windows amd64, Go 1.27.0）で実行。

| コマンド | exit | 要点 |
|---|---|---|
| `gofmt -l cmd/createcode/init.go cmd/createcode/init_test.go cmd/createcode/main.go internal/config/config.go internal/config/config_test.go` | 0 | 出力なし |
| `go vet ./...` | 0 | 指摘なし |
| `go test ./internal/config -count=1` | 0 | ok 1.540s |
| `go test ./cmd/createcode -run 'TestInit' -count=1 -timeout=300s` | 0 | ok 2.909s、全ケース PASS |
| `go test ./cmd/createcode -count=1 -timeout=900s` | 0 | ok 371.429s |
| `git diff --check` | 0 | 空白エラーなし |
| BOM / CRLF 検査（変更 6 ファイル） | - | すべて BOM=False, CRLF=0 |

手動 CLI 確認（一時ディレクトリ、`USERPROFILE` / `HOME` / `CREATECODE_*` を隔離、ダミーキー使用、ネットワークなし）:

- `createcode init --yes --cwd <tmp>\ws --provider commandcode --api-key-env DUMMY_KEY --model deepseek/deepseek-v4.1-flash`
  - `.createcode` を 2 ファイル作成、`go` / `node` / `git` / workspace を表示、`api key: stored from DUMMY_KEY`、`run` / `serve` / `doctor` の 3 行を表示。
  - ユーザ設定に `provider` / `api_key_env` / `model`、完了記録にバージョン付き JSON を確認。状態ファイルにキー値は無し。
- 同じコマンドの再実行で `createcode is already set up (completed ...)` と短い案内だけを表示。完了記録は不変。

## 秘密の扱い

- キー値は引数で受け取らない。`--api-key-env` は環境変数名だけを受け、値は環境変数から読む。
- 保存は既存の `config.SetSecret`（`~/.createcode/secrets.json`、0600、Windows は ACL 制限）に限定。完了記録・ユーザ設定・標準出力・`--json` レポートには値を書かない。
- テストはダミー値で、標準出力と `onboarding.json` に値が含まれないこと、秘密ストアにだけ保存されることを確認する。
- `--verify` は解決済み設定のキーを使い、エラー時も値を出力しない。

## 未実装・既知の問題

- 対話入力は stdin が TTY のときだけ。TTY の自動テストは無く、非対話経路をテストしている。
- `--provider` は保存ラベルと `--api-key-env` の既定名にだけ使う。プロバイダ固有の base URL へは変換しない。
- `--verify` は OpenAI 互換の `/models` を叩く。Anthropic / Gemini の native Ping は無い。
- `--verify` は実ネットワークを使う（テストは `httptest` のみ）。未指定時の確認は設定解決だけ。
- 完了記録はユーザ単位。プロジェクト単位の完了状態は持たない。
- `--force` の実行が設定保存後に失敗した場合、以前の完了記録は残る（完了済みのままになる）。ロールバックはしない。
- UI 側のオンボーディングは対象外（`desktop/**` と UI 文書は未変更）。
- `onboard` サブコマンドは従来の簡易 scaffold 確認として残している。

## 次の一手

- プロバイダごとの base URL と native な到達確認（Anthropic / Gemini）を追加する。
- TTY の対話 UX（番号選択のページング、既定値の確認）を手動または疑似端末で検証する。
- 失敗時の部分適用を避けるため、設定と完了記録のトランザクション境界を検討する。
