# T34 Git 自動コミット（ID42）実装計画

作成日: 2026-10-12
対象: CreateCode リポジトリ `C:\src\createcode`（branch `review/createcode-current`）

## 目的
ID42「Git 自動コミット」（P1, F4, 現状 planned）を implemented にする。エージェント実行で生じたワークスペースの変更を、明示コマンド `createcode commit` および `run --auto-commit` で git にコミットできるようにする。ローカル（一時 git リポジトリ）で完全に検証可能。

## 変更対象ファイル
- `internal/gitops/gitops.go`（新規）— `IsRepo` / `Commit` / `Result`。`git add -A` → `git commit -m`。変更なしは `Committed=false`（エラーにしない）。
- `internal/gitops/gitops_test.go`（新規）— 一時 git リポジトリでの e2e（コミット・ハッシュ・変更なし・空メッセージ・非リポジトリ）。
- `cmd/createcode/commit.go`（新規）— `commitCmd`（`-m`/`--message`、`--cwd`、`--json`）と `commitMessage(goal, prompt)`。
- `cmd/createcode/commit_test.go`（新規）— `commitCmd` の e2e＋検証経路、`commitMessage`、`run --auto-commit` のフラグ認識。
- `cmd/createcode/main.go` — dispatch に `case "commit":`、`runCmd` に `--auto-commit`（成功後に `gitops.Commit`。失敗は警告のみで run は成功のまま）、usage/help 追記。
- `docs/archive/createcode-t34-autocommit-plan-2026-10.md`（本ファイル）。

## 仕様
- `createcode commit -m MESSAGE [--cwd DIR] [--json]`
  - `--cwd`（既定カレント）で `git add -A .` して `MESSAGE` でコミット（`--cwd` 配下のツリーに限定。`--cwd` がリポジトリのサブディレクトリなら外の変更は巻き込まない）。
  - 変更が無いときは `nothing to commit`（exit 0、`--json` は `{"committed":false}`）。
  - `-m` 未指定／非 git リポジトリはエラー。未知フラグはエラー。
  - 出力: `committed <short-hash>: <subject>`（subject はメッセージ先頭行）。
- `createcode run --auto-commit ...` — run が**成功**した場合のみ、ワークスペースの変更を `createcode: <goal または prompt の先頭行>` でコミット。コミット失敗は stderr の警告に留め、run の終了コードは変えない（自動処理が本流を壊さない）。
- メッセージ生成 `commitMessage(goal, prompt)`: goal 優先、無ければ prompt。先頭行のみ、本文 72 rune 上限（`createcode: ` 接頭辞は別）、空なら `createcode: automated changes`。

## 手順
1. `internal/gitops` を実装（`git` ランナーは `worktree` と同型。失敗時も stdout/stderr を返し「nothing to commit」を判定）。
2. `cmd/createcode/commit.go` に `commitCmd` と `commitMessage` を追加。
3. `runCmd` に `--auto-commit` を追加し、成功後にコミット（警告のみ）。dispatch・usage/help 更新。
4. テスト（gitops e2e、commitCmd e2e＋検証、commitMessage、run フラグ認識）。
5. Check: `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -timeout 120s -count=1 ./...` 全緑。
6. CLI スモーク: 一時 git リポジトリで変更を作り `commit -m "..."` を実行、`git log` に反映されることを確認。
7. 独立レビュー → 台帳 ID42 planned→implemented / plan 追記 → コミット → push → CI 確認。

## Check 方法
- `go test -timeout 120s -count=1 ./...` 全緑。
- `internal/gitops` テストが一時リポジトリで実コミットを検証（`git log --oneline` 相当）。
- `cmd.TestCommitCmd*` が一時リポジトリで `commitCmd` の出力と `git log` を検証。

## Non-goals
- コミットメッセージの LLM 生成（固定の決定的メッセージを使う）。
- push / PR 作成（既存 `gh`・`pr` の範囲）。
- コミット対象の選択（常に `git add -A .`＝`--cwd` 配下のワークスペース全体。個別パス指定は不可）。
- 既存の自動処理（checkpoint/revert）の挙動変更。
