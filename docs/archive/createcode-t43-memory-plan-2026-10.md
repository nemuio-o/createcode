# T43 プロジェクト自動メモリ（ID61）実装計画

作成日: 2026-10-12
対象: CreateCode リポジトリ `C:\src\createcode`（branch `review/createcode-current`）

## 目的
ID61「自動メモリ」（P1, F5, 現状 planned）を implemented にする。プロジェクト固有の覚え書きを `.createcode/memory.md` に蓄積し、`createcode run`/`chat` のシステムプロンプトへ**自動で読み込む**（`projectRules` に統合）。`createcode memory show|add|path` で内容の確認・追記・場所表示。ローカルで完全に検証可能。

## 変更対象ファイル
- `internal/memory/memory.go`（新規）— `Path(root)`、`Load(root)`、`Append(root, text)`。
- `internal/memory/memory_test.go`（新規）— Load（欠落/内容）、Append（作成・追記・複数回・空文字エラー・改行の扱い）。
- `cmd/createcode/memory.go`（新規）— `memoryCmd`（`show`（既定）/`add TEXT`/`path`、`--cwd DIR`）。
- `cmd/createcode/memory_test.go`（新規）— `memory add`→`show` の実ファイル検証、`projectRules` が memory を自動同梱すること。
- `cmd/createcode/main.go` — dispatch に `case "memory":`、`projectRules` が `.createcode/memory.md` を連結、usage/help 追記。
- `docs/archive/createcode-t43-memory-plan-2026-10.md`（本ファイル）。

## 仕様
- 保存先 `<root>/.createcode/memory.md`。`Load` は無ければ空文字を返す（エラーにしない）。
- `Append(root, text)`: `text` を TrimSpace。空はエラー。`# Memory` ヘッダが無ければ付けて、`- <text>` の行を末尾に追加（既存内容は保持。折り返しはせず、内部改行は空白に畳む）。
- `createcode memory [show] [--cwd DIR]` → 内容を stdout（空は `no memory` を stderr）。
- `createcode memory add <text...> [--cwd DIR]` → 追記。追加したパスを stdout。
- `createcode memory path [--cwd DIR]` → パスを stdout。
- `projectRules(ws)`: 既存の `AGENTS.md` / `.createcode/AGENTS.md` に加えて `.createcode/memory.md` を連結（重複は除外）。`run`/`chat` のシステムプロンプトに自動で入る＝「自動メモリ」。
- `--cwd=` 空・未知フラグは usage エラー。`add` の text 空は usage エラー。

## 手順
1. `internal/memory` を実装。
2. `cmd/createcode/memory.go` に `memoryCmd`。
3. `main.go`: dispatch、`projectRules` 拡張、usage 更新。
4. テスト（memory、cmd、projectRules 同梱）。
5. Check: `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -timeout 120s -count=1 ./...` 全緑。
6. CLI スモーク: 一時プロジェクトで `memory add`→`memory show`、`projectRules` 同梱はテストで担保。
7. 独立レビュー → 台帳 ID61 planned→implemented / plan 追記 → コミット → push → CI 確認。

## Check 方法
- `go test -timeout 120s -count=1 ./...` 全緑。
- `memory` テストが実ファイルで Load/Append を検証。
- `cmd.TestMemoryCmd` が add→show、`TestProjectRulesIncludesMemory` が自動同梱を実データで検証。

## Non-goals
- LLM による自動要約・自動抽出（明示 `add` のみ。読み込みは自動）。
- ユーザー横断（グローバル）メモリ、検索・階層化。
- memory 内容のトークン上限管理・自動剪定。
- 既存 `AGENTS.md` 同梱機構の挙動変更。
