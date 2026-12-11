# T24 Issueからタスク作成（ID74）実装計画

作成日: 2026-10-12
対象: CreateCode リポジトリ `C:\src\createcode`（branch `review/createcode-current`）

## 目的
ID74「Issueからタスク作成」（P1, F7）を実装する。GitHub の Issue を取得し、そのままエージェントに渡せるタスク文（プロンプト）へ変換する。既存は `internal/github`（T23 で追加）が `gh run list` のみラップしているので、Issue 取得を同パッケージに追加し、CLI `createcode issue` を新設する。PR 系（75–77）でも使える gh ラッパの拡張第2弾。

## 変更対象ファイル
- `internal/github/github.go` — `Issue` 構造体、`IssueView`、`Issues`、`Issue.Prompt()`、`issueFields`。
- `internal/github/github_test.go` — 引数組み立て・JSON 解析・エラー伝播・プロンプト整形のテスト。
- `cmd/createcode/main.go` — dispatch に `case "issue":`、`issueCmd(args)` を追加、usage/help 追記。
- `docs/archive/createcode-t24-issue-plan-2026-10.md`（本ファイル）。

## 仕様（`createcode issue`）
- `createcode issue list [--repo O/R] [--state open|closed|all] [--limit N] [--json]`
  - `gh issue list --json <fields> --limit N [--state S] [--repo R]`。
  - 既定出力: 1 行 1 件 `#<num> [<state>] <title>  <labels>  <url>`。
- `createcode issue view <number> [--repo O/R] [--json] [--prompt]`
  - `gh issue view <num> --json <fields> [--repo R]`。
  - 既定出力: title / url / labels / 本文。
  - `--prompt`: タスク文（`Issue.Prompt()`）だけを出力（`createcode run` へそのまま渡せる形）。
  - `--json`: 取得した Issue を整形 JSON で出力。
- 取得フィールド: `number,title,body,state,url,author,labels`。
- gh 失敗 / 未知サブコマンド / 数値でない番号 / 未知フラグは非ゼロ終了。
- Issue 取得は読み取りのみ（GitHub への書き込みなし）。

## 手順
1. `internal/github` に Issue 型・取得関数・Prompt() を追加＋テスト。
2. `issueCmd` を main.go に追加、dispatch・usage/help 更新。
3. Check: `gofmt -l .` / `go build ./...` / `go vet ./...` / `go test -count=1 ./...`。
4. CLI スモーク: `createcode issue view <n> --repo <known>` は外部副作用ありのため、`--json`/整形は偽 Runner テストで担保。実 gh が使える場合のみ実 Issue で 1 件確認。
5. 独立レビュー → 台帳 ID74 planned→implemented / plan 追記 → コミット → push → CI 確認。

## Check 方法
- `go test -count=1 ./...` 全緑、`internal/github` の Issue テスト緑。
- 未知サブコマンド・不正番号で非ゼロ終了。