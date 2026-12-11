# CreateCode T64 — ローカル変更管理画面（ID125）

作成: 2026-10-12 / 担当: worker C (parallel/c) / 対象: UI

## 目的
- UI 層の追加部品として、`ui` パッケージに **ローカル変更セットのモデルと描画**を実装する。
- 台帳 **ID125 ローカルGit操作・変更管理UI**（planned）。

## Non-goals
- 実際の Git 操作（`internal/gitops` が担当）、差分本体、TUI 描画。
- `cmd/createcode` の配線（integrator が `serve.go` にマウント）。

## 変更対象
- `ui/changes.go`（新規）:
  - `ChangeStatus`（added/modified/deleted/renamed/untracked）、`Change{Path,NewPath,Status,Staged}`。
  - `ChangeSet` — `Add`（path 単位で置換、staged は保持）、`List`（コピー）、`Staged`/`Unstaged`、
    `Stage`/`Unstage`（対象数を返す）、`Counts`、`Clean`。
  - `RenderChanges(list)` — エスケープ済みリスト（staged マーカー、rename の矢印、空状態）。
- `ui/ui_test.go`: Add/置換/staged 保持、Stage/Unstage の件数、Staged/Unstaged、Counts、
  List のコピー性、Render の staged/rename/エスケープ/空。
- `docs/createcode-ui-contract.md`: ID125 を追記。

## Check
- `gofmt -l ui`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 全緑。
- 注: Windows の `core.autocrlf=true` チェックアウトでは既存ファイルが CRLF のため
  `gofmt -l .` が既存ファイルを列挙する（LF 前提の CI では空）。新規 `ui/` は LF で clean。
