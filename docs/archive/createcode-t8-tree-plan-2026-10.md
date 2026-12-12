# CreateCode — T8「ファイル操作」実装計画（ID33 ファイルツリー）

作成: 2026-10-11 / リポジトリ: `C:\src\createcode`
対象ブランチ: `review/createcode-current`（基点 commit `9df3e0f`）

## 0. 背景

T8 のファイル操作。ID33「ファイルツリー」は partial（`glob` で一覧はできるがツリー構造が無い）。ワークスペース限定・読み取り専用の `tree` ツールを追加する。

## 1. 目的（T8 / ID33）

| ID | 機能 | 現状 | 本ターン |
|----|------|------|----------|
| 33 | ファイルツリー | partial | `tree` ツール（read-only）を追加 → implemented |
| 36/63 | 差分ビューア / ファイル内ツール | partial/planned | 維持 |

## 2. Non-goals

- UI ツリー（F3/F8）、フォルダ操作（ID126）。

## 3. 設計

- `internal/tool/tree.go`: `TreeTool`（Name `tree`, `RequiresApproval()=false`）。
  - 引数: `path?`（既定 "."、`WS.Resolve` で境界検査）, `depth?`（既定 2, 上限 6）, `max_entries?`（既定 200）。
  - ディレクトリを平坦読みして名前順（ディレクトリ優先）にインデント表示。`.git` を除外。**deny glob を除外**（`t.WS.denied`）。`max_entries` 超過で打ち切り表示。
- `internal/tool/defaults.go`: `DefaultRegistry` と `ReadOnlyRegistry` の両方に追加（読み取り専用ツールなので plan/ask/architect でも使える）。

## 4. 変更対象ファイル

- `internal/tool/tree.go`（新規）＋ `tree_test.go`
- `internal/tool/defaults.go`
- `docs/archive/createcode-trace-136.csv`（ID33）、`docs/archive/createcode-plan-2026-10.md`、本計画書

## 5. Check

- `gofmt -l .`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...`
- 追加テスト: `TestTreeTool`（入れ子表示、`.git` 除外、depth 制限、escape 拒否）。

## 6. 結果（実測）

- `tree` ツールを追加（`DefaultRegistry`＋`ReadOnlyRegistry`）。path/depth/max_entries、`.git` と deny glob 除外、workspace 境界（escape 拒否）。
- Test: `TestTreeTool`（入れ子表示、`.git` 除外、depth 制限、escape 拒否）。
- Check（実測）: `gofmt -l .` 空 / `go build ./...` 0 / `go vet ./...` 0 / `go test -count=1 ./...` FAIL なし。

