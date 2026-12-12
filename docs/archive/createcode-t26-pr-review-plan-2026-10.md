# T26 Pull Requestレビュー（ID76）実装計画

作成日: 2026-10-12
対象: CreateCode リポジトリ `C:\src\createcode`（branch `review/createcode-current`）

## 目的
ID76「Pull Requestレビュー」（P1, F7）を実装する。PR の詳細と diff を取得し、エージェントに渡せるレビュータスク文を生成する CLI `createcode pr review <n>` を追加する。読み取り専用。T25 の `pr` コマンド群を拡張する。

## 変更対象ファイル
- `internal/github/github.go` — `PRDiff`（`gh pr diff`）、`ReviewPrompt`（レビュータスク文の生成）。
- `internal/github/github_test.go` — PRDiff の引数/エラー/`--repo` 省略、ReviewPrompt の整形/trim/空 diff。
- `cmd/createcode/main.go` — `prCmd` に `review` サブコマンド（`--repo/--json/--prompt`）、`--state` を list 以外で拒否、usage/help 更新。
- `cmd/createcode/pr_test.go` — review の検証経路（番号必須、`--prompt` の誤用、`--state` の誤用）。
- `docs/archive/createcode-t26-pr-review-plan-2026-10.md`（本ファイル）。

## 仕様（`createcode pr review <number>`）
- `--repo O/R`、`--json`、`--prompt`。
- 既定出力: PR 詳細（`printPRDetail`）＋ diff。
- `--json`: `{"pr": <PRDetail>, "diff": "<text>"}`。
- `--prompt`: `github.ReviewPrompt(detail, diff)` のレビュータスク文のみ。
- 読み取り専用（`gh pr view` / `gh pr diff` のみ。レビューの投稿は行わない）。
- 番号不正 / 未知フラグ / `--state`（list 以外）/ create 専用フラグ / `--prompt`（review 以外）は exit 1。

## 手順
1. `internal/github` に `PRDiff`・`ReviewPrompt` を追加＋テスト。
2. `prCmd` に `review` を追加、usage/help 更新。
3. Check: `gofmt -l .` / `go build ./...` / `go vet ./...` / `go test -count=1 ./...`。
4. CLI スモーク（実 gh, read-only）: `pr review <n> --repo cli/cli`、`--prompt`、`--json`。
5. 独立レビュー → 台帳 ID76 planned→implemented / plan 追記 → コミット → push → CI 確認。

## Check 方法
- `go test -count=1 ./...` 全緑、PRDiff/ReviewPrompt テスト緑。
- `createcode pr review <n> --prompt` がレビュータスクを出力。レビュー投稿は行わない（read-only）。