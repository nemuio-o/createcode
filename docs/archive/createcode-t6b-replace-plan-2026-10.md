# CreateCode — T6「データ保全と監査」実装計画（ID128 横断置換）

作成: 2026-10-11 / リポジトリ: `C:\src\createcode`
対象ブランチ: `review/createcode-current`（基点 commit `3ddea0e` = T6 前半完了）

## 0. 背景

T6 の残り。ID128「ファイル内検索・横断置換」は、ファイル内検索（`grep`）はあるが**横断置換**が無い。ワークスペース限定・承認必須の `replace` ツールを追加する。

## 1. 目的

| ID | 機能 | 現状 | 本ターン |
|----|------|------|----------|
| 128 | ファイル内検索・横断置換 | partial（grep のみ、横断置換なし） | `replace` ツール（literal/regex、glob 限定、workspace 限定、承認必須）→ implemented |
| 98 | 秘密情報保護 | partial | partial 維持（secret redaction は別途） |
| 103/107/113/124/130 | 認証/プライバシー/export・delete/復旧/storage | partial | partial 維持 |

## 2. Non-goals

- 秘密値のレダクション（ID98）、serve 認証強化（ID103）。
- 置換の取り消し（`checkpoint`/`revert` が担う。`recordBefore` は呼ぶ）。

## 3. 設計

- `internal/tool/replace.go`: `ReplaceTool`（Name `replace`, `RequiresApproval()=true`）。
  - 引数: `pattern`（必須）, `replacement`（必須）, `path?`（既定="."、`WS.Resolve` で境界検査）, `glob?`（既定="*"、`filepath.Match` をファイル名に適用）, `regex?`, `max_files?`（既定100）。
  - `.git`/`.createcode` を除外、バイナリをスキップ。
  - **2段階**: まず全対象を収集し、`checkWrite`（外部変更検出）で全対象を検証してから書き込む（1件でも競合すれば何も書かない）。`recordBefore`→書込→`noteWrite`。`max_files` 超過で打ち切り（通知）。
- `internal/tool/defaults.go`: `DefaultRegistry` に追加（`ReadOnlyRegistry` には入れない＝非可変モードでは使えない）。

## 4. 変更対象ファイル

- `internal/tool/replace.go`（新規）＋ `replace_test.go`
- `internal/tool/defaults.go`
- `docs/archive/createcode-trace-136.csv`（ID128）、`docs/archive/createcode-plan-2026-10.md`、本計画書

## 5. Check

- `gofmt -l .`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...`
- 追加テスト: `TestReplaceLiteralWithGlob`（glob 限定・件数）、`TestReplaceRegex`、`TestReplaceRejectsEscapeAndEmpty`、`TestReplaceMaxFilesStops`。

## 6. 結果（実測）

- `ReplaceTool` を追加（`DefaultRegistry` のみ）。literal/regex、glob 限定、`max_files`、`.git`/`.createcode` 除外、バイナリ除外、2段階（全対象の `checkWrite` 検証後に書込）。
- 独立レビューで **[P1] を検出 → 修正**: 走査で見つけた**ファイル symlink を辿ってワークスペース外を読み書きしうる**問題。`filepath.WalkDir` のエントリで `d.Type()&os.ModeSymlink != 0` を除外し、加えて実体パスがワークスペース内であることを `withinRealRoot`（`EvalSymlinks`＋`Rel`）で検証。`[P2]` の `max_files` ちょうど一致時の誤「打ち切り」表示も修正（追加前に上限判定）。競合検査が既 read ファイル限定な点は write/edit と同挙動（既知）。
- Test: `TestReplaceLiteralWithGlob` / `TestReplaceRegex` / `TestReplaceRejectsEscapeAndEmpty` / `TestReplaceMaxFilesStops` / `TestReplaceMaxFilesExactNoTruncation` / `TestReplaceExcludesGitAndBinary` / `TestReplaceSkipsSymlink`（Windows は symlink 権限が無く **SKIP**、Linux CI で実測）。
- Check（実測）: `gofmt -l .` 空 / `go build ./...` 0 / `go vet ./...` 0 / `go test -count=1 ./...` FAIL なし / `go test -count=10 ./internal/tool` ok。


