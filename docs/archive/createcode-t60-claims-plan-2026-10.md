# CreateCode — T60「並列作業の衝突防止（リソース claim）」実装計画

作成: 2026-10-12 / リポジトリ: `C:\src\createcode`
対象: 台帳 ID30（並列作業の衝突防止, F6, P1, partial）

## 0. 背景

`internal/parallel` は DAG を同時実行上限つきで走らせるが、複数タスクが同一リソース（ファイル・
worktree 等）を触る衝突はスケジューラ側で防がず、`cmd` の worktree 差分突き合わせで事後検出するだけ
（ID30 partial）。

## 1. 目的

`internal/parallel` にスケジューラレベルの衝突防止を追加する。タスクが「排他リソース」を宣言すると、
同じリソースを宣言した別タスクが同時に走らない（後発は先行の完了を待つ）。

## 2. Non-goals

- `cmd/createcode/main.go` での claim 生成（どのファイル/worktree を宣言するか）の配線（integrator 所有）。
- worktree の自動マージ・変更突き合わせ（worker B の worktree 側）。
- リソース名の解釈（不透明な文字列。ファイルパスでもよい）。

## 3. 設計（`internal/parallel/parallel.go`）

- `Options.Claims map[string][]string`（task id → 排他リソース名）。
- スケジューラゴルーチン内に `held map[string]string`（resource → 保持 task id）と、`claimsFree` /
  `takeClaims` / `releaseClaims` を追加（ロック不要。スケジューラのみが触る）。
- 起動条件に `claimsFree(id)` を追加。保持中のリソースを要求するタスクは起動を保留し、他タスクの
  完了（`doneCh` 受信・drain）で `releaseClaims` して解放後に起動する。
- `inflight==0` では保持リソースは必ず解放済みのため、claim による恒久的な block は発生しない
  （budget の一時保留と同じ扱い。既存の block 判定は不変）。

## 4. 変更対象ファイル

- `internal/parallel/parallel.go`
- `internal/parallel/claims_test.go`（新規）
- 本計画書

## 5. Check

- `gofmt -l .`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...`
- 追加テスト: `TestClaimsSerializeSameResource`（同一リソースは直列・両方 done）/
  `TestClaimsDistinctResourcesRunParallel`（別リソースは並列）/
  `TestClaimsAllSerializeAndComplete`（全同一リソースでも全 done・デッドロックなし）。
- 回帰: 既存 `parallel` テスト緑（同時実行上限・budget・キャンセル・依存）。
