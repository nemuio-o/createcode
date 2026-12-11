# T23 CI結果取得（ID79）実装計画

作成日: 2026-10-12
対象: CreateCode リポジトリ `C:\src\createcode`（branch `review/createcode-current`、HEAD=`28b90e6`）

## 目的
ID79「CI結果取得」（P1, F7）を実装する。既存は `createcode gh <args...>` の素通しのみ（`ghCmd`, main.go:1968）で、CI の状態を構造化して取得・表示する手段が無い。`gh run list --json` をラップし、現在ブランチの CI 実行を一覧・判定・（任意で）待機できる `createcode ci` を追加する。将来の GitHub 系（PR 74–77 等）で再利用できるよう `internal/github` に gh/git を薄くラップする。

## 変更対象ファイル
- `internal/github/github.go`（新規）— `Runner`（テスト用に差し替え可能な実行関数）、`Exec`（os/exec 実装）、`Run` 構造体、`Runs(ctx, runner, dir, repo, branch, limit)`、`CurrentBranch(ctx, runner, dir)`。
- `internal/github/github_test.go`（新規）— 偽 Runner で引数組み立て・JSON 解析・エラー伝播・ブランチ検出を検証。
- `cmd/createcode/main.go` — dispatch に `case "ci":`、`ciCmd(args)` を追加。usage/help に `ci` を追記。
- `docs/archive/createcode-t23-ci-plan-2026-10.md`（本ファイル）。

## 仕様（`createcode ci`）
- オプション: `--branch B`（既定: 現在の git ブランチ。検出不可なら全ブランチ）、`--repo O/R`（既定: gh が推論）、`--limit N`（既定 5）、`--json`、`--watch`（最新実行が completed になるまで 15 秒間隔で最大 15 分ポーリング）。
- 既定出力: 1 行 1 実行 `[conclusion|status] <workflow>  <title>  short-sha  <url>`（結論未定は status を表示）。
- `--json`: `gh run list` の JSON をそのまま整形出力（パイプ用途）。
- gh 未導入/未認証/失敗時は gh の出力を含むエラーを返す（exit 1）。

## 手順
1. `internal/github` を実装＋テスト。
2. `ciCmd` を main.go に追加、dispatch・usage/help 更新。
3. Check: `gofmt -l .` / `go build ./...` / `go vet ./...` / `go test -count=1 ./...`。
4. CLI スモーク: 実リポジトリで `createcode ci --limit 1` と `--json` を実行（gh 認証済み）。偽 gh が要る場合は `github_test.go` で担保。
5. 独立レビュー → 台帳 ID79 planned→implemented / plan 追記 → コミット → push → CI 確認。

## Check 方法
- `go test -count=1 ./...` 全緑、`github` パッケージテスト緑。
- `createcode ci --repo nemuio-o/createcode --branch review/createcode-current --limit 1` が直近 CI を表示。
- 未知フラグ・gh 失敗時に非ゼロ終了。