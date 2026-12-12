# CreateCode — T7「Git・プロジェクト管理」実装計画（ID7 エージェント複製）

作成: 2026-10-11 / リポジトリ: `C:\src\createcode`
対象ブランチ: `review/createcode-current`（基点 commit `65fb4a5`）

## 0. 背景

T7 の残り。ID7「エージェント複製」は既存 `agents add/rm` はあるが**複製が無い**。ローカル（SQLite）で完結するため実装する。

## 1. 目的（T7 / ID7）

| ID | 機能 | 現状 | 本ターン |
|----|------|------|----------|
| 7 | エージェント複製 | planned | `agents dup <src> <dst>` を追加 → implemented |
| 37/42/117 | 差分コメント/Git自動コミット/プロジェクト管理 | planned | planned 維持 |

## 2. Non-goals

- Git 自動コミット（ID42）、差分コメント（ID37）、プロジェクト管理（ID117）。

## 3. 設計

- CLI: `createcode agents dup <src> <dst>`（`copy` 別名）。既存 agent 定義（model/cwd/mode/system）を新名で複製。
- `internal/session` は既存の `GetAgent` / `CreateAgent` を使用（`name` は UNIQUE のため既存 dst はエラー）。
- usage に `dup` を追記。

## 4. 変更対象ファイル

- `cmd/createcode/main.go`（`agents dup`）、`cmd/createcode/agents_test.go`
- `docs/archive/createcode-trace-136.csv`（ID7）、`docs/archive/createcode-plan-2026-10.md`、本計画書

## 5. Check

- `gofmt -l .`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...`
- 追加テスト: `TestAgentsDupCmd`（add→dup→GetAgent の内容一致、未知 src エラー、usage エラー）。
- CLI 実機: `agents add` → `agents dup` → `agents` 一覧で 2 件。

## 6. 結果（実測）

- `agents dup <src> <dst>`（`copy` 別名）を追加。既存 agent 定義を新名で複製。
- Test: `TestAgentsDupCmd`（add→dup→GetAgent の内容一致、未知 src エラー、usage エラー）。CLI 実機: `agents add a` → `agents dup a b` → `agents` で 2 件表示。
- Check（実測）: `gofmt -l .` 空 / `go build ./...` 0 / `go vet ./...` 0 / `go test -count=1 ./...` FAIL なし。

