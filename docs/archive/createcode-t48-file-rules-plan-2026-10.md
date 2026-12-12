# CreateCode — T48「ファイル別ルール」実装計画

作成: 2026-10-12 / リポジトリ: `C:\src\createcode`
対象: 台帳 ID63（ファイル別ルール, F6, P1, planned）

## 0. 背景

プロジェクト共通ルールは `AGENTS.md` / `.createcode/AGENTS.md` / `.createcode/memory.md` を
`cmd/createcode/main.go` の `projectRules` が連結して system プロンプトへ入れる（ID62）。特定の
ファイル種別にだけ効くルール（例: `**/*.go` に gofmt、`docs/**` に表記規約）を表現する仕組みが無い
（ID63 planned）。

## 1. 目的

`internal/config` にファイル別ルールのローダとマッチャを追加する。`.createcode/rules/*.md` を読み、
各ルールの glob に一致する workspace 相対パスのルール本文だけを返せるようにする。system プロンプトへ
の合成は integrator が行う。

## 2. Non-goals

- `cmd/createcode/main.go` への配線（integrator 所有）。
- ルールの優先順位・マージ規則の高度化（ファイル名昇順で連結、本文一致は重複排除）。
- ルール違反の自動検出・強制（表示用テキストのみ）。

## 3. 設計（`internal/config/rules.go`）

- `type Rule struct { Globs []string; Body string; Source string }`。
- `type FileRules struct { rules []Rule }`。
- `LoadFileRules(root string) (*FileRules, error)`:
  - `<root>/.createcode/rules/` 直下の `*.md` をファイル名昇順に読む。ディレクトリ不在は空（エラーなし）。
  - 各ファイル: 先頭の非空行が `globs:` なら、その値をカンマ/空白区切りの glob リストとして採用し、
    残りを本文にする。`globs:` 行が無ければ glob は `**`（全ファイル）で本文は全体。
  - 本文が空のファイルは無視。UTF-8 BOM と CRLF を許容。
- `(*FileRules).RulesFor(relPath string) []string`: glob が一致するルール本文を読込順で返す。同一本文は
  一度だけ。
- `(*FileRules).Empty() bool`。
- glob 一致: `**`（全一致）、末尾 `/**`（サブツリー）、先頭 `**/`（任意深さ）、それ以外は `path.Match`
  （全体一致またはベース名一致。`*.go` は任意の `.go` に一致）。`filepath.ToSlash` で正規化。
  循環依存回避のため config 内に小さな実装を持つ（path-deny と概ね同義＋先頭 `**/`）。

## 4. 変更対象ファイル

- `internal/config/rules.go`（新規）
- `internal/config/rules_test.go`（新規）
- 本計画書

## 5. Check

- `gofmt -l .`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...`
- 追加テスト: `TestLoadFileRulesParsesGlobs` / `TestLoadFileRulesDefaultsToAll` / `TestRulesForMatch` /
  `TestRulesForTrailingSubtree` / `TestLoadFileRulesMissingDir` / `TestLoadFileRulesSkipsEmptyBody` /
  `TestLoadFileRulesIgnoresNonMarkdown` / `TestLoadFileRulesBOMAndCRLF` / `TestRulesForDedupesBodies`。
