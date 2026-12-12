# T39 カスタムエージェント定義（ファイルベース, ID65）実装計画

作成日: 2026-10-12
対象: CreateCode リポジトリ `C:\src\createcode`（branch `review/createcode-current`）

## 目的
ID65「カスタムエージェント定義」（P1, F6, 現状 planned）を implemented にする。エージェント定義を DB（`agents add`）だけでなく、バージョン管理できるファイル（`.createcode/agents/<name>.md`、ユーザー既定 `~/.createcode/agents/<name>.md`）でも定義できるようにし、`run --agent NAME` / `chat --agent NAME` がファイルを優先して読む。ローカル（一時ディレクトリ）で完全に検証可能。

## 変更対象ファイル
- `internal/agentdef/agentdef.go`（新規）— `Def`、`ErrNotFound`、`Dir`/`UserDir`/`List`/`Load`/`Parse`。
- `internal/agentdef/agentdef_test.go`（新規）— Parse（front-matter/本文のみ/ヘッダのみ/未知キー/system と本文の連結）、List（project∪user）、Load（project 優先・未検出・不正名）。
- `cmd/createcode/main.go` — `loadAgent(name)` → `loadAgent(root, name)`（ファイル優先→DB）。呼び出し 2 箇所（`runCmd`・`chatCmd`）を `cwd` 引数付きに更新。`listAgentsCmd(args)` に `--cwd` 対応＋ファイル由来エージェントを `(file)` として併記。`agents` の usage 追記。
- `cmd/createcode/agentdef_test.go`（新規）— `loadAgent` のファイル優先、`listAgentsCmd` のファイル併記。
- `docs/archive/createcode-t39-agentdef-plan-2026-10.md`（本ファイル）。

## 仕様
- ファイル形式 `<name>.md`:
  - 先頭行が `---` のとき、次の `---` までを front-matter とし `model:` / `mode:` / `cwd:` / `system:` を読む（未知キーは無視）。残りを本文とする。先頭 UTF-8 BOM は許容する。
  - 先頭が `---` でないとき、または閉じ `---` が無いときは、**ファイル全体をシステムプロンプト本文**として扱う。
  - `System` は「front-matter の system 値」＋「本文」を空行で連結したもの（両方あれば連結、片方ならそれ）。
  - ファイル名（拡張子除く）が `^[A-Za-z0-9][A-Za-z0-9._-]*$` のもののみ有効。それ以外・存在しない場合は `ErrNotFound`。
- 解決順: プロジェクト `<root>/.createcode/agents/<name>.md` → ユーザー `~/.createcode/agents/<name>.md`。
- `loadAgent(root, name)`: ファイルがあればそれを `session.AgentDef` に変換して返す。無ければ従来どおり DB（`GetAgent`）。ファイル名が不正でも DB にフォールバック（`ErrNotFound` 扱い）。
- `agents list [--cwd DIR]`（引数なしの `agents` も同義）: DB のエージェントに加え、ファイル由来を `NAME  (file)  model=..  mode=..` の形で一覧。`--cwd` 既定はカレント。

## 手順
1. `internal/agentdef` を実装。
2. `main.go` の `loadAgent` を root 付きに変更し 2 箇所更新、`listAgentsCmd` を `--cwd`＋ファイル併記に。
3. テスト（agentdef、loadAgent 優先、list 併記）。
4. Check: `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -timeout 120s -count=1 ./...` 全緑。
5. CLI スモーク: 一時プロジェクトに `.createcode/agents/rev.md` を置き `agents list --cwd <dir>` が `(file)` 付きで表示。
6. 独立レビュー → 台帳 ID65 planned→implemented / plan 追記 → コミット → push → CI 確認。

## Check 方法
- `go test -timeout 120s -count=1 ./...` 全緑。
- `agentdef` テストが Parse/List/Load を実ファイルで検証。
- `cmd.TestLoadAgentFilePrecedence` がファイル→`session.AgentDef` 変換を、`TestAgentsListIncludesFile` が一覧のファイル併記を検証。

## Non-goals
- DB エージェントの移行・削除（既存 `agents add/rm/dup` は不変）。
- ファイルからの `agents add`（保存・同期）機能。
- front-matter の YAML 完全対応（`key: value` の単純行のみ）。
- エージェントの継承・テンプレート。
