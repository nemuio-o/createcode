# T41 初回起動・セットアップ（onboarding, ID122）実装計画

作成日: 2026-10-12
対象: CreateCode リポジトリ `C:\src\createcode`（branch `review/createcode-current`）

## 目的
ID122「初回起動・セットアップウィザード」（P0, MVP blocking, F5, 現状 planned）を implemented にする。初回利用者が 1 コマンドで足場を作り、次に何をすべきか分かるようにする `createcode onboard [--cwd DIR] [--json]` を追加。**非対話**（無人実行・CI・テストで安全）で、`.createcode/` の既定ファイル生成（既存は上書きしない）＋ API キー／プロジェクト種別／dev サーバー検出＋次ステップ提示を行う。ローカルで完全に検証可能。

## 変更対象ファイル
- `cmd/createcode/main.go` — `onboardCmd` を追加。`initCmd` の足場生成を `ensureScaffold(cwd) ([]string, error)` に抽出して `initCmd` と共有（テンプレは定数化）。dispatch に `case "onboard":`、usage/help 追記。
- `cmd/createcode/onboard_test.go`（新規）— `ensureScaffold`／`onboardCmd`（text・`--json`・API キー有無）／エラー経路。
- `docs/archive/createcode-t41-onboard-plan-2026-10.md`（本ファイル）。

## 仕様
- `createcode onboard [--cwd DIR] [--json]`
  - 足場: `<cwd>/.createcode/` を作成し、`verify`・`config` が無ければ既定テンプレで作成（**既存は上書きしない**）。作成したパスを報告。
  - 診断（読み取りのみ）: API キーの有無（`config.ResolveFor`）、dev サーバー検出（`devserver.Detect`）、プロジェクト種別（node/go/python、`package.json`/`go.mod`/`pyproject.toml`/`manage.py`）。
  - 次ステップ提示: API キー未設定なら環境変数での設定方法（`CREATECODE_API_KEY`。値は config に書かない）、`createcode run "<task>"`、検出時は dev サーバー情報。
  - テキスト出力は人間可読、`--json` は `{dir, created[], api_key, project, dev, next[]}`。
  - `--cwd=` 空・未知フラグは usage エラー。
- **対話プロンプトは行わない**（無人運用・再現性優先）。`initCmd` の出力仕様は不変。

## 手順
1. `initCmd` から `ensureScaffold` を抽出（テンプレ定数化）。出力（created/exists/initialized）は現状維持。
2. `onboardCmd` を追加。
3. dispatch・usage 更新。
4. テスト（ensureScaffold 冪等、onboard text/json、キー有無、エラー）。
5. Check: `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -timeout 120s -count=1 ./...` 全緑。
6. CLI スモーク: 一時ディレクトリで `onboard --cwd <dir>`（キー有無）と `--json`、`init` の出力が従来どおり（created/exists/initialized）であること。
7. 独立レビュー → 台帳 ID122 planned→implemented / plan 追記 → コミット → push → CI 確認。

## Check 方法
- `go test -timeout 120s -count=1 ./...` 全緑。
- `cmd.TestEnsureScaffold` が実ファイル生成と冪等性を検証。
- `cmd.TestOnboardCmd` が text/`--json` の内容とキー有無を実データで検証。

## Non-goals
- 対話的な入力プロンプト（TTY ウィザード）。
- API キーの取得・保存の自動化（値を書き込まない）。
- ネットワーク疎通・アカウント作成。
- `init` の既存出力仕様の変更。
