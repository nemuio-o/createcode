# T27 レビュー指摘の自動修正（ID77）実装計画

作成日: 2026-10-12
対象: CreateCode リポジトリ `C:\src\createcode`（branch `review/createcode-current`）

## 目的
ID77「レビュー指摘の自動修正」（P1, F7）を実装する。PR のレビューコメント（インライン指摘含む）を収集し、各指摘を修正させるエージェント用タスク文を生成する CLI `createcode pr fix <n>` を追加する。T26（PR レビュー）の基盤を使い、GitHub 系 73–77 の最後を締める。読み取り専用（指摘の取得のみ。修正の適用はエージェントが `run` 経由で行う）。

## 変更対象ファイル
- `internal/github/github.go` — `ReviewComment` 型、`ReviewComments`（`gh api repos/<owner>/<name>/pulls/<n>/comments`、repo 未指定時は `gh repo view --json nameWithOwner` で解決）、`FixPrompt`。
- `internal/github/github_test.go` — ReviewComments の repo 解決/引数/エラー、FixPrompt の整形/コメント 0 件。
- `cmd/createcode/main.go` — `prCmd` に `fix <number>` サブコマンド（`--repo/--json/--prompt`）、`--prompt` を review/fix で許可、usage/help 更新。
- `cmd/createcode/pr_test.go` — fix の検証経路（番号必須、`--prompt` の誤用）。
- `docs/archive/createcode-t27-pr-fix-plan-2026-10.md`（本ファイル）。

## 仕様（`createcode pr fix <number>`）
- `--repo O/R`、`--json`、`--prompt`。
- 取得: PR 詳細（`PRView`）＋ レビューコメント（`ReviewComments`）。
- 既定出力: 各コメントを `path:line (by user)` ＋本文で列挙。
- `--json`: `{"pr": <PRDetail>, "comments": [<ReviewComment>...]}`。
- `--prompt`: `github.FixPrompt(detail, comments)` の修正タスク文のみ（`createcode run` に渡せる）。
- 読み取り専用。repo は `--repo` 優先、無ければカレントから `gh repo view` で解決。解決不可なら exit 1。
- 番号不正 / 未知フラグ / `--state`（list 以外）/ `--prompt`（review/fix 以外）/ 不正 repo 形式は exit 1。コメント 0 件は正常（`--prompt` は「no review comments」を返す）。

## 手順
1. `internal/github` に `ReviewComment`・`ReviewComments`・`FixPrompt` を追加＋テスト。
2. `prCmd` に `fix` を追加、`--prompt` の許可条件を review/fix に、usage/help 更新。
3. Check: `gofmt -l .` / `go build ./...` / `go vet ./...` / `go test -count=1 ./...`。
4. CLI スモーク（実 gh, read-only）: コメント付き PR で `pr fix <n>` / `--prompt` / `--json`。無ければ取得が空を返すことを確認。
5. 独立レビュー → 台帳 ID77 planned→implemented / plan 追記 → コミット → push → CI 確認。

## Check 方法
- `go test -count=1 ./...` 全緑、ReviewComments/FixPrompt テスト緑。
- `createcode pr fix <n> --repo O/R --prompt` が修正タスクを出力。GitHub への書き込みなし。