# CreateCode — T47「同時実行・リソース制限」実装計画

作成: 2026-10-12 / リポジトリ: `C:\src\createcode`
対象: 台帳 ID102（同時実行・リソース制限, F0, P0, MVP必須, planned）

## 0. 背景

同時実行の制御は現状 `internal/parallel` の `MaxConcurrency`（1 DAG 内）と、`cmd/createcode/serve.go`
の生 `chan struct{}` セマフォ（グローバル1段・待機上限超過で 503）に散在する。プロセス全体および
セッション単位の上限を一箇所で表現する再利用可能なリミッタが無い（ID102 planned）。

## 1. 目的

`internal/run.Limiter` を追加する。プロセス全体の同時実行上限とセッション単位の同時実行上限を
1 つの型で表現し、ブロッキング取得（`ctx` 連動）と非ブロッキング取得を提供する。`run`/`queue`/
`serve`/`parallel` の各実行経路が同じリミッタを共有できるようにする。

## 2. Non-goals

- OS レベルの CPU/メモリ上限（pure-Go で可搬に強制できない）。本項目の「リソース制限」は
  **同時実行数**の上限として定義する。
- `cmd/createcode/main.go` / `serve.go` への配線（integrator 所有）。
- 待機上限（タイムアウト→503）のポリシー。呼び出し側が `ctx` の deadline で表現する。

## 3. 設計（`internal/run/limit.go`）

- `type Limiter struct { mu; globalMax, sessionMax int; global int; sessions map[string]int; notify chan struct{} }`。
- `NewLimiter(globalMax, sessionMax int) *Limiter`。上限 `<= 0` は無制限。
- `(*Limiter).Acquire(ctx, sessionID string) (release func(), err error)`:
  - `ctx` 済みは予約せず `ctx.Err()`。空きが無ければ `notify` チャネルで待機し、解放時に再確認。
  - 返す `release` は **冪等**（`sync.Once`）。二重解放でカウントを破壊しない。`sessionID` が空なら
    グローバル上限のみに数える。
- `(*Limiter).TryAcquire(sessionID) (release func(), ok bool)`: 非ブロッキング。満杯なら `ok=false`。
- `(*Limiter).Active(sessionID) (global, session int)`: 現在値（診断・`status` 表示用）。
- `nil` レシーバは無制限として扱う（`Acquire` は no-op release、`TryAcquire` は true）。任意の
  リミッタを安全に省略できる。
- 取得・解放は `mu` で保護し、解放時に `notify` を閉じて待機者を起こす（`internal/parallel.Budget`
  と同じ待機パターン）。

## 4. 変更対象ファイル

- `internal/run/limit.go`（新規）
- `internal/run/limit_test.go`（新規）
- 本計画書

## 5. Check

- `gofmt -l .`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...`
- 追加テスト: `TestLimiterGlobalLimit` / `TestLimiterPerSessionLimit` / `TestLimiterEmptySessionCountsGlobal` /
  `TestLimiterAcquireBlocksUntilRelease` / `TestLimiterAcquireContextCancelled` / `TestLimiterReleaseIdempotent` /
  `TestLimiterNilUnlimited` / `TestLimiterTryAcquireUnlimitedAndClamp`。
- integrator: `serve.go` の生セマフォを `run.Limiter` に置換し、`queue`/`schedule` 実行にも同じ
  リミッタを適用（`main.go` は未変更）。
