# CreateCode — M0 slice: `internal/core` scaffolding + run-control delegation

作成: 2026-10-13 / 対象: M0（internal/core 足場） / ブランチ: `parallel/a`

## 0. 背景

`cmd/createcode/main.go` の run 経路と `serve.go` の `runPromptCore` が、エージェント構築〜ターンループを
重複して持つ。リファクタ M0 の目的は `internal/core` を新設し、run を core へ委譲して挙動を変えないこと。

## 1. 本スライス（依存安全・挙動不変）

`internal/core` を新設し、**run 制御（ターンループ）** を core へ移設して cmd から委譲する。CLI の
引数・出力・テストは不変。`cmd/createcode/main.go` は変更しない（同一パッケージの `run_control.go` で
委譲するため）。

## 2. Non-goals（後続スライス）

- エージェント構築（registry/system/hooks/budget/retries/compact）の core 化（M0 の残り／M1 の6重複統合）。
- serve.go の `runPromptCore` の core 委譲。
- API/イベント基盤（M2/M3）。

## 3. 変更

- 新規 `internal/core/run.go`: `StopDone/StopMaxTurns/StopCancelled/StopError`、`TurnResult`、`TurnFunc`、
  `ObjectivePrompt`、`ContinuationPrompt`、`RunTurns`、`DoneEvaluator`（cmd から忠実に移設）。
- `cmd/createcode/run_control.go`: cmd 内名（`stopDone` 等・`turnResult`・`objectivePrompt`・
  `continuationPrompt`・`runTurns`・`doneEvaluator`）を core への薄い委譲に置換。
- 新規 `internal/core/run_test.go`: ターンループの移設テスト（doc/成功/上限/キャンセル/エラー/done 評価）。

## 4. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- `go test ./internal/core/ ./cmd/createcode/` 緑（既存 `run_control_test.go` 不変で緑）。
