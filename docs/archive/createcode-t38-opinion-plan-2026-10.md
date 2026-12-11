# T38 セカンドオピニオン（ID31）実装計画

作成日: 2026-10-12
対象: CreateCode リポジトリ `C:\src\createcode`（branch `review/createcode-current`）

## 目的
ID31「セカンドオピニオン」（P1, F6, 現状 planned）を implemented にする。同じプロンプトを複数のモデルへ投げ、回答を並べて比較できるようにする（`createcode opinion --model M1 --model M2 ... "<prompt>"`）。ローカル（httptest スタブ）で完全に検証可能。

## 変更対象ファイル
- `internal/opinion/opinion.go`（新規）— `Result` と `Ask(ctx, client, models, prompt, system) []Result`（各モデルを逐次実行、失敗は `Error` に記録し致命扱いにしない）。
- `internal/opinion/opinion_test.go`（新規）— httptest スタブで成功・失敗（500）・複数モデルを検証。
- `cmd/createcode/opinion.go`（新規）— `opinionCmd`（`--model`（2 回以上必須）／`--system`／`--cwd`／`--profile`／`--json`）。
- `cmd/createcode/opinion_test.go`（新規）— httptest スタブを `CREATECODE_BASE_URL` に向けた end-to-end＋エラー経路。
- `cmd/createcode/main.go` — dispatch に `case "opinion":`、usage/help 追記。
- `docs/archive/createcode-t38-opinion-plan-2026-10.md`（本ファイル）。

## 仕様
- `createcode opinion --model M1 --model M2 [--model M3 ...] [--system S] [--cwd DIR] [--profile NAME] [--json] "<prompt>"`
  - `--model` は 2 個以上必須（1 個以下はエラー）。モデル名は `resolveModelID` で正規化。
  - `--system` 省略時は system メッセージ無し。
  - 各モデルへ「system（任意）+ user prompt」を送り、`ChatResponse.Choices[0].Message.Content` を取得。
  - あるモデルの失敗は `ERROR: <msg>` として表示し、他モデルの結果は保持（全体はエラーにしない）。
  - 設定・API キーは `config.LoadProfileFor(cwd, profile)`。API キー無しはエラー。
  - `--json`: `[{"model","content","error"}]`。
  - テキスト: `== <model> ==` の後に本文（失敗は `ERROR: ...`）。
  - prompt 空・未知フラグ・値欠落は usage エラー。
- 逐次実行（並列化しない。決定的でテスト容易）。

## 手順
1. `internal/opinion` を実装。
2. `cmd/createcode/opinion.go` に `opinionCmd`。
3. dispatch・usage/help 更新。
4. テスト（internal の httptest、cmd の e2e＝スタブ、エラー経路）。
5. Check: `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -timeout 120s -count=1 ./...` 全緑。
6. CLI スモーク: ローカル httptest は CLI 単体では不可のため、`opinion` の usage エラー（モデル 1 個・prompt 無し）を確認。データ経路はテストで担保。
7. 独立レビュー → 台帳 ID31 planned→implemented / plan 追記 → コミット → push → CI 確認。

## Check 方法
- `go test -timeout 120s -count=1 ./...` 全緑。
- `opinion.TestAsk` が httptest で成功・失敗混在を実データ検証。
- `cmd.TestOpinionCmd` が httptest を `CREATECODE_BASE_URL` に向けて `opinionCmd` を端から端まで検証。

## Non-goals
- 並列実行・多数モデルの投票・合議（`team`/`second opinion` の拡張は別項目）。
- ツール呼び出し・エージェントループ（単発の `Chat` のみ）。
- 履歴の保存（結果は標準出力のみ。`--session` 連携は対象外）。
