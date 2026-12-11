# CreateCode — T56「エージェントチーム」実装計画

作成: 2026-10-12 / リポジトリ: `C:\src\createcode`
対象: 台帳 ID32（エージェントチーム, F6, P2, 発展, planned）

## 0. 背景

専門エージェント（ID24 組み込み、ID65 カスタム定義）は個別に呼べるが、複数の専門エージェントを
ひとつのタスクに並行で当てて結果を集める「チーム」の実行機構が無い（ID32 planned）。

## 1. 目的

`internal/agent` にチーム実行のプリミティブを追加する。名前付きの専門エージェント群
（system プロンプト・任意モデル）を同一プロンプトで並行実行し、結果をチーム順で集約する。

## 2. Non-goals

- `cmd/createcode/main.go` の `team` コマンド／チーム定義ファイルの配線（integrator 所有）。
- メンバー間の議論・合議・リードによる統合（本項目は並行実行＋結果集約まで）。
- 結果の永続化（親子 run は `run.BeginChild` 側で integrator が配線）。

## 3. 設計（`internal/agent/team.go`）

- `type TeamMember struct { Name, System, Model string }`、`type Team struct { Name string; Members []TeamMember }`。
- `(Team).Validate()`: メンバー 1 人以上・各 `Name` 非空・重複なし。
- `type MemberResult struct { Member TeamMember; Output string; Err error }`。
- `type TeamMemberRunner func(ctx, m TeamMember, prompt string) (string, error)`。
- `RunTeam(ctx, team, prompt, run, maxConcurrency) ([]MemberResult, error)`:
  - 検証エラーと事前キャンセルは `error`。既定同時実行 2。
  - 各メンバーを goroutine で実行し、セマフォで同時実行数を制限。結果はチーム順を保持。
  - メンバー単位の失敗は他メンバーを止めない（`MemberResult.Err` に格納）。
  - キャンセル後は `run` を呼ばず、そのメンバーに `ctx.Err()` を格納。
- `TeamSummary(results) (ok, failed int)`。

## 4. 変更対象ファイル

- `internal/agent/team.go`（新規）
- `internal/agent/team_test.go`（新規）
- 本計画書

## 5. Check

- `gofmt -l .`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...`
- 追加テスト: `TestTeamValidate` / `TestRunTeamRunsInOrder` / `TestRunTeamBoundedConcurrency` /
  `TestRunTeamMemberErrorIsolated` / `TestRunTeamPreCancelled` / `TestRunTeamInvalidTeam`。
- 回帰: 既存 `agent` テスト緑。
