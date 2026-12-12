# CreateCode — T45「タスクサイズ別実行」実装計画

作成: 2026-10-12 / リポジトリ: `C:\src\createcode`
対象: 台帳 ID22（タスクサイズ別実行, F6; planned at initial writing, runtime wiring added 2026-11-04）

## 2026-11-04 利用経路の統合

- `internal/agent` の決定的分類器と戦略（small: 8 steps/0 retries、medium: 25/0、large: 60/1）を実行経路に適用した。
- CLI `run`/`chat`、HTTP prompt/queue、TaskTool子Agent、schedule、parallel、GitHub flow、ACP promptで同じ分類を使う。明示したステップ上限はサイズ既定を上書きし、空でない `CREATECODE_RETRIES` は自動リトライ値を上書きする。ACPの予算値はworkspace解決後のconfigから読む。
- ACPのsynthetic completer testでsmallの8回、largeの9回成功、明示した3回上限、明示的なretry=0、workspace budget factoryを確認した。`cmd/createcode` の既存大規模prompt/明示上限テストも通過。
- 分類は長さ・行数・語句に基づくヒューリスティックであり、規模選択UIや `--size` はない。サイズ表示、分類品質の代表タスク評価、実provider、Wails/WebView2受け入れは未検証。一般的な「large」誤分類がないとは証明していない。
- これはコード/APIテストまでの証拠で、ID22はDesktop/API/Behavior全体でPartialのまま扱う。Race jobは起動していない。

## 0. 背景

台帳 ID22「タスクサイズ別実行」は planned。T4（`createcode-t4-retry-budget-plan-2026-10.md` §2）で
「タスクサイズの分類と自動モデル/上限選択」として当時 Non-goal に据えていた。本ターンで
`internal/agent` に対話ループの実行パラメータをタスク規模に応じて選ぶ仕組みを追加する。

## 1. 目的

プロンプトからタスク規模（small / medium / large）を決定的に分類し、規模ごとの実行戦略
（tool-step 上限・リトライ回数・任意のモデル上書き）を選んで Agent に適用できるようにする。

- 分類は決定的（乱数・外部呼び出しなし）で、同じ入力は常に同じ規模になる。
- 既定戦略は medium = 現行既定（`defaultMaxSteps=25`, retries 0）と一致させ、既存挙動を変えない。
- モデル上書きは未設定（空）を既定とし、外部リソースなしでテスト可能。

## 2. Non-goals

- プロバイダ実機でのモデル自動選択の検証（外部リソース必須）。
- 実行時間・メモリ等トークン以外のリソース予算。
- `--size` の手動指定とプロバイダ実機でのモデル自動選択。

当初はCLI/APIへの統合を本計画の対象外としていた。2026-11-04に利用可能化ロードマップを進めるため、手動サイズ選択を追加せず全てのAgent実行入口へ自動戦略を統合した。

## 3. 設計（`internal/agent/size.go`）

- `type Size string` / 定数 `SizeAuto` `SizeSmall` `SizeMedium` `SizeLarge`。
- `type Strategy struct { Size; MaxSteps int; Retries int; Model string }`。
- `DefaultStrategies map[Size]Strategy`:
  - small: MaxSteps 8 / Retries 0 / Model ""
  - medium: MaxSteps `defaultMaxSteps` (25) / Retries 0 / Model ""
  - large: MaxSteps 60 / Retries 1 / Model ""
- `Classify(prompt string) Size`: 決定的ヒューリスティック。
  - 空 → small。
  - large: rune 長 ≥ 800、または行数 ≥ 8、または規模キーワード（refactor/migrate/architecture/
    codebase/entire/all files/複数ファイル/全体/リファクタ/移行 等）を含む。
  - small: rune 長 ≤ 160 かつ行数 ≤ 2 かつ規模キーワードなし。
  - それ以外 → medium。
- `StrategyFor(size Size) Strategy`: 未知サイズは medium の戦略へフォールバック。
- `ParseSize(s string) (Size, error)`: `auto|small|medium|large`（大小・前後空白許容）。他はエラー。
- `ResolveStrategy(prompt string, force Size) Strategy`: `force` が auto/空なら `Classify`、そうでなければ
  `force` を使い `StrategyFor` を返す。
- `Agent.ApplyStrategy(s Strategy)`: `SetMaxSteps` / `SetRetries` / `SetPrimary` を適用（0 値は既存 defaults を
  尊重する既存 setter のクランプに従う）。`SetPrimary` は空文字を無視し `primary` を更新する。

## 4. 変更対象ファイル

- `internal/agent/size.go`（新規）
- `internal/agent/size_test.go`（新規）
- `internal/agent/agent.go`（`SetPrimary` 追加のみ）
- 本計画書

## 5. Check

- `gofmt -l .`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...`
- 追加テスト: `TestClassifySize`（境界・キーワード・空）/ `TestParseSize` / `TestStrategyForFallback` /
  `TestResolveStrategy`（auto と強制）/ `TestApplyStrategy`（maxSteps/retries/primary 反映と空 Model 無視）。
- 回帰: `TestSetMaxStepsLimitsToolLoop` / `TestRetriesZeroKeepsSingleFallback` 緑。
