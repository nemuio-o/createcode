# T42 外部資料読み込み（ID72）実装計画

作成日: 2026-10-12
対象: CreateCode リポジトリ `C:\src\createcode`（branch `review/createcode-current`）

## 目的
ID72「外部資料読み込み」（P1, F6, 現状 planned）を implemented にする。`createcode run --include FILE`（繰り返し可）で外部資料（仕様書・ログ等）をプロンプトに同梱してエージェントへ渡せるようにする。ワークスペース外へのパス逸脱は拒否。ローカル（一時ディレクトリ）で完全に検証可能。

## 変更対象ファイル
- `internal/attach/attach.go`（新規）— `File`、`Load(root, paths)`（root 配下に限定して読込）、`Render(prompt, files)`（フェンス付きで後置）。
- `internal/attach/attach_test.go`（新規）— Load（相対/絶対/欠落/ディレクトリ/`../` 逸脱）・Render（空/1件/複数/改行）。
- `cmd/createcode/main.go` — `runCmd` に `--include`（繰り返し可）を追加し、プロンプト確定後に `attach.Load`＋`Render` を適用（usage/run flags help 追記）。
- `cmd/createcode/attach_test.go`（新規）— `runCmd --include` の値欠落・欠落ファイル・逸脱エラー（provider 呼び出し前に失敗）。
- `docs/archive/createcode-t42-attach-plan-2026-10.md`（本ファイル）。

## 仕様
- `createcode run [--include FILE]... "<prompt>"`
  - `FILE` は `--cwd`（既定カレント）基準。絶対パスも可。
  - ワークスペース外（`root` の外）へ出るパス、存在しないパス、ディレクトリはエラー（provider 呼び出し前に終了）。
  - プロンプトは `prompt\n\n### Included: <path>\n```\n<content>\n```\n...` の形に連結（`Render`）。プロンプト空は従来どおり usage エラー。
  - `--include` の値欠落はエラー。`--include=` の空値はエラー。
- `Render`: files が空なら prompt をそのまま返す。末尾の余分な改行は除去。
- `Load`: `root` を絶対化し、各 path を解決して `filepath.Rel` が `..` で始まらないことを確認してから読む。加えて `EvalSymlinks` で実体解決し、`realRoot` 外を指す symlink/junction 経由の逸脱も拒否する（`internal/tool/workspace.go` と同じ方針）。

## 手順
1. `internal/attach` を実装。
2. `runCmd` に `--include` を追加し、プロンプト確定後（空チェックの後・config ロードの前）に適用。
3. テスト（attach、runCmd のエラー経路）。
4. Check: `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -timeout 120s -count=1 ./...` 全緑。
5. CLI スモーク: 一時ファイルを作り `run --include` のエラー経路（欠落・逸脱）を確認。実データ経路はテストで担保。
6. 独立レビュー → 台帳 ID72 planned→implemented / plan 追記 → コミット → push → CI 確認。

## Check 方法
- `go test -timeout 120s -count=1 ./...` 全緑。
- `attach.TestLoad` が逸脱拒否・欠落・ディレクトリを実ファイルで検証、`attach.TestRender` が連結形式を検証。
- `cmd.TestRunIncludeErrors` が provider 前に失敗することを検証。

## Non-goals
- `chat` への `--include` 追加（run のみ。将来項目）。
- URL・stdin からの読み込み（ローカルファイルのみ）。
- トークン上限に応じた自動切り詰め（そのまま同梱）。
- バイナリ・巨大ファイルの特別扱い。
