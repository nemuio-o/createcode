# CreateCode — T7「Git・プロジェクト管理」実装計画（ID38 パス単位の承認/拒否）

作成: 2026-10-11 / リポジトリ: `C:\src\createcode`
対象ブランチ: `review/createcode-current`（基点 commit `9ccc8a7` = T7 前半完了）

## 0. 背景

T5 でツール単位の allow/deny を追加。ID38「ファイル単位の承認」は、ツールではなく**対象パス**単位の制御が無い。T5 の `approval.Policy` をパス glob 対応に拡張する（ローカル・テスト可能）。

## 1. 目的（T7 / ID38）

| ID | 機能 | 現状 | 本ターン |
|----|------|------|----------|
| 38 | ファイル単位の承認 | partial（ツール単位のみ） | **パス glob の deny**（`deny_path`）を追加、`allow`/`Auto` より優先 → implemented |
| 7/37/42/117 | エージェント複製/差分コメント/Git自動コミット/プロジェクト管理 | planned | planned 維持 |

## 2. Non-goals

- 対話的なファイル単位レビュー UI、Git 自動コミット（ID42）、差分コメント（ID37）。

## 3. 設計

- `internal/approval.Policy` に `denyPaths []string` を追加。`Approve` は **tool deny → path deny → tool allow → base** の順で判定（path deny は fail-safe）。
- パスはツール引数の `path`（`write`/`edit`/`read`/`replace` 等）から抽出。`path` を持たないツール（`bash` 等）には影響しない。
- glob は `path.Match`（スラッシュ区切り固定、`*` は `/` を跨がない）。末尾 `/**` は配下すべてに一致。全体パスとベース名の双方で照合。
- 設定: `.createcode/permissions` の `deny_path=a,b` と環境変数 `CREATECODE_DENY_PATHS`（カンマ/空白区切り）。既存の `LoadPolicy` 経由で run/chat/serve/parallel/schedule/task 子へ自動適用。

## 4. 変更対象ファイル

- `internal/approval/policy.go` ＋ `policy_test.go`
- `docs/archive/createcode-trace-136.csv`（ID38）、`docs/archive/createcode-plan-2026-10.md`、本計画書

## 5. Check

- `gofmt -l .`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...`
- 追加テスト: `TestPolicyPathDenyBeatsAllowAndAuto`（deny_path が allow/Auto に優先、パス無しツールは委譲）、`TestMatchPath`（`**`/`dir/**`/`*.env`/`docs/*.md`）、`TestLoadPolicyDenyPathsFileAndEnv`。

## 6. 結果（実測）

- `Policy` に `denyPaths` を追加。`Approve` は tool deny → path deny → allow → base。`deny_path`（設定ファイル）と `CREATECODE_DENY_PATHS`（env）を `LoadPolicy` が合算。パスは引数 `path` から抽出し、`path.Match`（`*` は `/` を跨がない）＋末尾 `/**` で照合。
- **レビュー [P1] を修正（本コミット）**: path deny が `Approve` 経由（承認要ツール）のみで、承認不要ツール `read`/`grep`/`glob` には効かなかった。`Policy.DeniedCall(tool, args) bool` を追加し、`Agent.runTool` が**全ツール一律**で引数付き deny を確認するように変更（`read` の `deny_path` もブロック）。テスト `TestDeniedCallPathDenyForReadTool` / `agent.TestPolicyDenyPathBlocksReadTool` を追加。
- Test: `TestPolicyPathDenyBeatsAllowAndAuto` / `TestMatchPath` / `TestLoadPolicyDenyPathsFileAndEnv` / `TestDeniedCallPathDenyForReadTool` / `agent.TestPolicyDenyPathBlocksReadTool`。回帰 `TestPolicy*` / `TestDeniedToolRecordsNoIntentOrHook` 緑。
- **レビュー [P2] を修正（本コミット）**: `deny_path` はトップレベル `path` 引数のみ照合のため、`replace`（`path` はディレクトリ、実書込は glob 一致ファイル）で**書込バイパス**が可能だった。`Workspace` に deny glob を保持（`NewWorkspace` が `<root>/.createcode/permissions` の `deny_path` ＋ env `CREATECODE_DENY_PATHS` を `approval.LoadDenyPaths` で読込み）し、`read`/`write`/`edit` は `checkDenied` で拒否、`replace` は deny 対象ファイルをスキップ。`approval.MatchPath` を公開し照合を共有。テスト `TestWorkspaceDenyPathsFromPermissions` / `TestReadWriteEditRespectDenyPath` / `TestReplaceSkipsDeniedPaths`。
- 既知: `deny_path` は**ファイルパス**に作用する。`bash` のような path 無しツールは tool deny で制御。
- **レビュー [P1] を修正（本コミット）**: `grep`/`glob` が deny を迂回（`grep` は denied ファイルの内容を、`glob` は denied パスの名前を列挙可能）だった → `GrepTool` の walk と `GlobTool` の列挙で `t.WS.denied(rel)` を除外（`replace` と同様）。テスト `TestGrepRespectsDenyPath` / `TestGlobRespectsDenyPath`。
- Check（実測）: `gofmt -l .` 空 / `go build ./...` 0 / `go vet ./...` 0 / `go test -count=1 ./...` FAIL なし。


