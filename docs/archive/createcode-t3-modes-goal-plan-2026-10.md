# CreateCode — T3「実行制御（モード・目標・完了条件・自動継続）」実装計画

作成: 2026-10-11 / リポジトリ: `C:\src\createcode`
対象ブランチ: `review/createcode-current`（基点 commit `31cdc7f` = T2 完了）

## 0. 背景

ChatGPT 由来の25ターン計画のうち T1（残存リスク）・T2（エージェント実行管理）は完了。本書は **T3** の計画。運用は「実装 → Check（コマンド）→ 独立レビュー → 1集約コミット」。外部リソース（GitHub/Slack/CI/実LLM API 等）が必須の検証は行わず、ローカル（fake provider・temp repo・SQLite）で証明できる範囲を implemented 化する。

## 1. 目的（T3）

実行制御を明確化し、台帳の次を実装する:

| ID | 機能 | 現状 |
|----|------|------|
| 11 | Askモード | partial（plan と同一の read-only） |
| 12 | Planモード | partial |
| 13 | Act／Codeモード | partial（mode 名は `build`） |
| 14 | Architectモード | planned（`architect` 分岐なし） |
| 15 | 目標設定 | planned（goal 概念なし） |
| 16 | 自動継続 | planned（1 Run 内の tool ループのみ） |
| 17 | 完了条件 | planned（step 上限のみ） |

## 2. Non-goals

- UI / TUI / desktop（F3/F8）
- 外部サービス連携（GitHub/Slack/CI 等。T13/T15/T19 のうち外部認証必須のもの）
- pause/resume（T22）、ContextOS 本体

## 3. 現状の実測（根拠 file:line）

- モード: `run`/`chat` の既定は `build`（main.go:238,770）。`plan`/`ask` は `tool.ReadOnlyRegistry` を選ぶのみ（main.go:371-372, 818-820）。`architect` 文字列は 0 件。未知 mode の検証なし。`serve` は既定 `plan`（serve.go）。
- 目標/完了条件/自動継続: goal 概念なし。`Agent.maxSteps`=25（agent.go:34,210）は1 Run 内の tool ループ上限。Run は 1 応答で終了。

## 4. 設計

### 4.1 モード（ID11-14）
- 正準モード: `ask` | `plan` | `build`（別名 `act`/`code`）| `architect`。別名は `build` へ正規化。
- **検証**: 未知モードはエラー（`run`/`chat` の引数解析時）。
- **ツール権限**: `ask`/`plan`/`architect` = `tool.ReadOnlyRegistry`、`build` = フル（現行踏襲）。
- **システムプロンプト**: モード別の既定プロンプトを追加。`--system` 指定時はそれを優先（上書き）。
  - `ask`: コードベースを調査して質問に答える。編集・計画は提示しない。
  - `plan`: 変更対象ファイル・手順・テストを列挙した実装計画を出す。編集しない。
  - `architect`: コンポーネント・インターフェース・トレードオフの設計案を出す。編集しない。
  - `build`: 実装する（現行）。
- モードはセッションに記録（`sessions.mode` 列を前進マイグレーションで追加。resume 時に既定として再利用）。

### 4.2 目標（ID15）
- `run`/`chat` に `--goal "..."` を追加。goal を run 台帳に保存し、初期メッセージに「Objective: <goal>」を含めてモデルへ渡す。
- goal 未指定時は prompt が実質目標（挙動不変）。

### 4.3 完了条件（ID17）
- `run` に `--done "<cmd>"` を追加。完了条件 = コマンドが exit 0。未指定なら「完了条件なし」= 1 応答で完了（現行互換）。
- 評価は既存の `bash`/`verify` 経路で実行（専用に安全側で read-only 実行）。評価結果は run 台帳に記録。

### 4.4 自動継続（ID16）
- `run` に `--max-turns N`（既定 1 = 現行）を追加。
- Run 終了後に完了条件を評価し、未達なら「ゴールに向けて継続」するプロンプトで次の Run を開始する。`N` 回または完了条件成立、またはキャンセルで停止。
- 各 Run の usage は合算（既存 SetBudget/usage を維持）。停止理由（`done` / `max-turns` / `cancelled` / `error`）を台帳へ記録。
- 台帳 `run` に `goal`/`done_cmd`/`max_turns`/`turns`/`stop_reason` を前進マイグレーションで追加し、`status` に表示。

## 5. 変更対象ファイル（予定）

- `internal/agent/agent.go` — モード別プロンプトの受け取り、goal の初期メッセージ注入（必要最小限）
- `internal/session/store.go` — `sessions.mode` 列、`run` の goal/done_cmd/max_turns/turns/stop_reason 列
- `internal/run/run.go` — run 台帳への goal/done/turns/stop_reason 記録
- `cmd/createcode/main.go` — モード検証・正規化、モード別プロンプト、`--goal`/`--done`/`--max-turns`、自動継続ループ
- `cmd/createcode/serve.go` — モード検証の共有（必要なら）
- `docs/archive/createcode-trace-136.csv` / `docs/archive/createcode-plan-2026-10.md`
- 各 `*_test.go`

## 6. 手順（Turn T3、1集約コミット）

1. モード検証・正規化・モード別プロンプト＋テスト
2. `sessions.mode` 列＋resume 既定
3. run 台帳の goal/done/turns/stop_reason 列＋API
4. `--goal`/`--done`/`--max-turns` と自動継続ループ＋テスト
5. `status` 表示更新、台帳・docs 更新

## 7. Check

- `gofmt -l .`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...`
- 実機スモーク（fake provider + temp repo）:
  - 未知 `--mode` がエラー、`ask`/`plan`/`architect` が read-only で書込ツールを持たない
  - `--goal` が初期メッセージと run 台帳に反映
  - `--done "test -f ok"` が成立するまで `--max-turns 3` で継続し、成立で停止
  - `status` に goal/done/turns/stop_reason が出る
- 台帳 CSV の対象IDを、実測で証明できたもののみ `implemented` へ更新

## 8. リスク / 判断

- **完了条件コマンドの実行**はユーザー指定であり `bash` ツールと同等の信頼境界（workspace 内・承認設定に従う）。
- 自動継続は usage を増やすため、`--max-turns` を必須の上限とし既定 1（現行互換）。
- モード別プロンプトは既定を上書きしない（`--system` 優先）。
