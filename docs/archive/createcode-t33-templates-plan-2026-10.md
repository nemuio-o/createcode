# T33 再利用タスクテンプレート（ID93）実装計画

作成日: 2026-10-12
対象: CreateCode リポジトリ `C:\src\createcode`（branch `review/createcode-current`）

## 目的
ID93「再利用タスクテンプレート」（P1, F6, 現状 planned）を implemented にする。よく使う指示を名前付きテンプレート（`.createcode/templates/<name>.md`、ユーザー既定 `~/.createcode/templates/<name>.md`）として保存し、`createcode run --template NAME [--var k=v]` で呼び出せるようにする。`{{key}}` プレースホルダを `--var` で展開。`createcode template list|show|path` で一覧・内容・場所を確認。ローカル（ファイル＋文字列）で完全に検証可能。

## 変更対象ファイル
- `internal/tasktpl/tasktpl.go`（新規）— `UserDir`/`ProjectDir`/`List`/`Load`/`Render`。
- `internal/tasktpl/tasktpl_test.go`（新規）— List（project 優先・重複排除・ソート）／Load（project 優先・未検出・不正名）／Render（展開・未知はそのまま・空白入り `{{ key }}`）。
- `cmd/createcode/template.go`（新規）— `templateCmd`（list/show/path）＋ run 連携用ヘルパ `templatePrompt`。
- `cmd/createcode/template_test.go`（新規）— `templateCmd` の各サブコマンド（`CREATECODE_TEMPLATES`/`--cwd` を一時ディレクトリに）＋ `--var` 解析＋ `templatePrompt` 合成。
- `cmd/createcode/main.go` — `runCmd` に `--template NAME` / `--var key=value`（繰り返し可）を追加、dispatch に `case "template":`、usage/help 追記。
- `docs/archive/createcode-t33-templates-plan-2026-10.md`（本ファイル）。

## 仕様
- 保存場所: プロジェクト `<root>/.createcode/templates/<name>.md`、ユーザー `CREATECODE_TEMPLATES`（未設定なら `~/.createcode/templates`）`/<name>.md`。プロジェクトがユーザーに優先。
- `name` は `^[A-Za-z0-9][A-Za-z0-9._-]*$` のみ（先頭は英数字。`/` `\` 空白・先頭 `.` を拒否）。`.md` は付けても付けなくても可（拡張子は正規化）。
- `createcode template list [--cwd DIR]` → 名前を 1 行ずつ（project∪user、ソート）。0 件は `no templates`（stderr）。
- `createcode template show <name> [--cwd DIR]` → 本文を stdout。未検出はエラー。
- `createcode template path [--cwd DIR]` → `project: <dir>` / `user: <dir>`。
- `createcode run --template NAME [--var k=v]... ["<prompt>"]` → テンプレート本文を `{{k}}`（前後空白許容）で展開してプロンプトにする。位置引数のプロンプトがあれば展開結果の後ろに空行区切りで連結。`--var` は `--template` と併用時のみ有効（単独は usage エラー）。展開結果＋プロンプトが空なら usage エラー。
- 未知の `{{k}}` はそのまま残す。
- テンプレート読込は `--cwd`（既定はカレント）基準。

## 手順
1. `internal/tasktpl` を実装（純粋なファイル＋文字列。名前検証・優先順・Render）。
2. `cmd/createcode/template.go` に `templateCmd` と `templatePrompt(root, name, vars, prompt)` を追加。
3. `runCmd` に `--template`/`--var` を追加し、プロンプト確定前にテンプレート展開を挟む。dispatch・usage/help 更新。
4. テスト（tasktpl、cmd の list/show/path、var 解析、合成）。
5. Check: `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -timeout 120s -count=1 ./...` 全緑。
6. CLI スモーク: 一時プロジェクトの `.createcode/templates/` にテンプレートを作り `template list/show/path` を実行。
7. 独立レビュー → 台帳 ID93 planned→implemented / plan 追記 → コミット → push → CI 確認。

## Check 方法
- `go test -timeout 120s -count=1 ./...` 全緑。
- `internal/tasktpl` テストが優先順・検証・展開を実ファイル／文字列で検証。
- `cmd.TestTemplateCmd*` が一時ディレクトリ（`CREATECODE_TEMPLATES` と `--cwd`）で list/show/path を実行して出力を検証。

## Non-goals
- テンプレートの編集 UI／`save`（ファイルを直接作る運用。`path` で場所を案内）。
- 変数の型・必須チェック、条件分岐などのテンプレート言語（`{{k}}` の単純置換のみ）。
- 外部 URL の取り込み。
- `chat` への `--template` 追加（`run` のみ）。
