# CreateCode — T5「権限と承認（操作権限・許可/拒否リスト）」実装計画

作成: 2026-10-11 / リポジトリ: `C:\src\createcode`
対象ブランチ: `review/createcode-current`（基点 commit `8e8ec59` = T4 完了）

## 0. 背景

夜間無人実行ロードマップの T1–T4 完了。本書は **T5**（ID94–98）のうち、ローカルで証明できる範囲を実装する。外部リソース必須の検証は行わない。

## 1. 目的（T5）

| ID | 機能 | 現状 | 本ターンの扱い |
|----|------|------|----------------|
| 94 | 操作権限設定 | partial | ツール単位の権限を**設定ファイル/環境変数**で指定可能に → implemented |
| 95 | コマンド承認 | partial | `bash` 等の承認は既存（`RequiresApproval`＋CLI ask）。専用テストが無いため **partial 維持** |
| 96 | 許可・拒否リスト | partial | `allow` / `deny` リストを追加（**deny は `--yes` より優先**）→ implemented |
| 97 | ワークスペース境界 | partial | 既存 `Workspace.Resolve`（絶対/`..`/symlink 脱出拒否）を変更せず **partial 維持** |
| 98 | 秘密情報保護 | partial | 本ターン対象外（T6 のデータ/監査で扱う）→ **partial 維持** |

## 2. Non-goals

- `bash`/`--done` の実行サンドボックス化（既知のトレードオフ。T6 以降）。
- tool 出力からの秘密値レダクション（ID98）。
- UI/TUI。

## 3. 設計

- `internal/approval` に `Policy` を追加。`Policy` は base `Approver` をラップし、
  - `deny` に含まれるツールは**常に拒否**（base が `Auto`/`--yes` でも拒否 = 安全側優先）。
  - `allow` に含まれるツールは**常に許可**（CLI の対話を省略）。
  - どちらにも無いツールは base（CLI ask / Auto / Deny）へ委譲。
- 設定ソース: `<root>/.createcode/permissions`（`allow=a,b` / `deny=x,y`、`#` コメント可）と環境変数 `CREATECODE_ALLOW` / `CREATECODE_DENY`（カンマ/空白区切り、ファイルと合算）。`approval.LoadPolicy(base, root)` で読み込み。
- CLI 適用: `run` / `chat` は base = `--yes` なら `Auto`、無ければ `CLI` を `LoadPolicy` でラップ。`serve` は `Auto` をラップ。task 子エージェントにも `SetRetries` を適用（T4 の非対称解消）。

## 4. 変更対象ファイル

- `internal/approval/policy.go`（新規）＋ `policy_test.go`
- `cmd/createcode/main.go`（run/chat/serve の approver ラップ、`subAgentRunner` に SetRetries）
- `docs/archive/createcode-trace-136.csv`（ID94/96）、`docs/archive/createcode-plan-2026-10.md`、本計画書
- （doc）`docs/archive/createcode-t4-retry-budget-plan-2026-10.md` §3 に「有限 budget 併用時は fail-closed が retries/fallback を抑止」を追記

## 5. Check

- `gofmt -l .`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...`
- 追加テスト（`internal/approval`）: deny が allow と base(Auto) に優先／allow が base(CLI) より優先でプロンプト無し／未該当は base 委譲／`ParsePolicy` データ解析／`LoadPolicy` のファイル＋env 合算。
- 回帰: 既存 `TestCLIApprover*`、`internal/tool` workspace 境界テスト緑。

## 6. 結果（実測）

- 独立レビュー（別コンテキスト）で **P0/P1 を検出 → 本ターン内で修正**:
  - **[P0] 修正**: `parallel` の `runSubagent` と scheduled の agent 生成が `approval.Auto{}` を直生成し policy を迂回していた → 両方に `approval.LoadPolicy` を適用（無人 auto-approve 経路でも deny が有効）。
  - **[P1] 修正**: approver は `RequiresApproval()` のツールしか照会しないため、承認不要ツール（read/grep/task/verify 等）への deny が no-op だった → `Agent.execTool` の先頭で `interface{ Denied(string) bool }` を確認し、**全ツール一律で deny を適用**（`deny=task` でサブエージェント起動も停止）。
  - **[P2] 対応**: permissions のインラインコメント（`allow=read # c`）を除去、値の大小文字を正規化（`Read`→`read`）。単体/統合テストに `TestParsePolicyInlineCommentAndCase` / `TestPolicyDeniesNonApprovalTool` を追加。
  - [P2] 保留: permissions の読み取り権限エラーを「ファイル無し」と同一視（fail-open）。`Allowed`/`Denied` は agent 側で使用開始。
- Check（実測）: `gofmt -l .` 空 / `go build ./...` 0 / `go vet ./...` 0 / `go test -count=1 ./...` FAIL なし / `go test -count=10 ./internal/approval` ok。

