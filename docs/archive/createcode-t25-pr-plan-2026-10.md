# T25 Pull Request作成（ID75）実装計画

作成日: 2026-10-12
対象: CreateCode リポジトリ `C:\src\createcode`（branch `review/createcode-current`）

## 目的
ID75「Pull Request作成」（P1, F7）を実装する。`gh pr` をラップし、PR の一覧・詳細取得・作成を行う CLI `createcode pr` を新設する。`internal/github`（T23/T24 で CI・Issue をラップ済み）に PR 系を追加し、PR レビュー（76）・自動修正（77）の基盤にする。一覧・詳細は読み取り専用、作成は明示コマンドのときだけ実行する。

## 変更対象ファイル
- `internal/github/github.go` — `PR`/`PRDetail`/`CreatePROptions` 型、`PRList`、`PRView`、`CreatePR`、フィールド定義。
- `internal/github/github_test.go` — 引数組み立て・JSON 解析・URL 抽出・エラー伝播・title 必須のテスト。
- `cmd/createcode/main.go` — dispatch に `case "pr":`、`prCmd(args)`、usage/help 追記。
- `docs/archive/createcode-t25-pr-plan-2026-10.md`（本ファイル）。

## 仕様（`createcode pr`）
- `createcode pr list [--repo O/R] [--state open|closed|merged|all] [--limit N] [--json]`
  - `gh pr list --json <fields> --limit N [--state S] [--repo R]`。既定出力 1 行 1 件 `#<num> [<state>] <title>  <head>→<base>  <url>`。
- `createcode pr view <number> [--repo O/R] [--json]`
  - `gh pr view <num> --json <fields> [--repo R]`。既定出力: title / state / head→base / mergeable / reviewDecision / +adds -dels / url / 本文。
- `createcode pr create [--title T] [--body B] [--base B] [--head H] [--repo O/R] [--draft] [--fill]`
  - `gh pr create` をラップ。`--fill` 時はタイトル/本文を commit から自動補完（`--fill`）。`--fill` でない場合は `--title` 必須。成功時は PR の URL を出力。
  - 作成は **明示的に `pr create` を実行したときのみ**（副作用あり。E2E は外部副作用のため未検証、と明記）。
- 取得フィールド（一覧）: `number,title,state,url,headRefName,baseRefName,isDraft,author`
- 取得フィールド（詳細）: 上記 + `body,additions,deletions,changedFiles,mergeable,reviewDecision`
- gh 失敗 / 未知サブコマンド / 不正番号 / 不正 limit / create で title 欠落は非ゼロ終了。

## 手順
1. `internal/github` に PR 型・取得・CreatePR を追加＋テスト。
2. `prCmd` を main.go に追加、dispatch・usage/help 更新。
3. Check: `gofmt -l .` / `go build ./...` / `go vet ./...` / `go test -count=1 ./...`。
4. CLI スモーク: `pr list`（実 gh・公開 repo, read-only）で 1 ページ確認。`pr create` は副作用のため実実行しない（偽 Runner テスト＋引数組み立て検証で担保）。
5. 独立レビュー → 台帳 ID75 planned→implemented / plan 追記 → コミット → push → CI 確認。

## Check 方法
- `go test -count=1 ./...` 全緑、`internal/github` の PR テスト緑。
- `createcode pr list --repo cli/cli --limit 2` が一覧を表示。`pr create`（title なし）が exit 1。