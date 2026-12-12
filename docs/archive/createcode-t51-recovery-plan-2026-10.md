# CreateCode — T51「異常終了後の復旧ウィザード」実装計画

作成: 2026-10-12 / リポジトリ: `C:\src\createcode`
対象: 台帳 ID124（異常終了後の復旧ウィザード, F0, P0, MVP必須, partial）

## 0. 背景

異常終了後の復旧材料は `internal/run` の `Reconcile`（失効 lease の run を `interrupted_unknown` 化）、
`FailStaleRunningJobs`（running job を failed 化）、`ListUnknown`（中断 run と tool 一覧）に散在し、
ウィザードが 1 回で必要な復旧ビューを得る口が無い。CLI には `reconcile`/`orphans` があるが、
復旧フローのバックエンドが統一されていない（ID124 partial）。

## 1. 目的

`internal/run.PrepareRecovery` を追加し、異常終了後の状態判定（中断 run の確定・stale job の確定・
中断 run の列挙）を 1 呼び出しにまとめる。ウィザード本体（対話プロンプト）は integrator が配線する。

## 2. Non-goals

- `cmd/createcode/main.go` の対話ウィザード／`reconcile` コマンドへの配線（integrator 所有）。
- 中断 run の自動再実行（復旧はユーザー判断。`Reconcile` 同様、再実行しない）。
- セッション削除・エクスポート等の後続アクション。

## 3. 設計（`internal/run/recover.go`）

- `type RecoverResult struct { Runs, Intents, Jobs int; Unknown []Unknown }`（JSON タグ付き）。
- `(*Store).PrepareRecovery(ctx, now int64) (*RecoverResult, error)`:
  1. `Reconcile(ctx, now)` で失効 run を確定（返り値 runs/intents）。
  2. `FailStaleRunningJobs(ctx)` でクラッシュ残りの running job を failed 化（返り値 jobs）。
  3. `ListUnknown(ctx)` で中断 run（tool 一覧付き）を取得。
- 副作用は既存 2 メソッドの合成のみ。冪等（クリーン状態で再実行しても変化なし）。

## 4. 変更対象ファイル

- `internal/run/recover.go`（新規）
- `internal/run/recover_test.go`（新規）
- 本計画書

## 5. Check

- `gofmt -l .`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...`
- 追加テスト: `TestPrepareRecoveryClassifiesCrashState` / `TestPrepareRecoveryIsIdempotentOnCleanState`。
- 回帰: `TestReconcileMarksExpiredAsUnknown` / `TestFailStaleRunningJobs` 緑。
