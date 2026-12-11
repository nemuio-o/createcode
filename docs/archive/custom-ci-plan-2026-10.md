# 独自 CI（GitHub Actions 非依存）計画 2026-10

## 目的

GitHub Actions の billing / spending limit に依存せず、このリポジトリの必須チェックをローカルで同一手順で実行し、結果を機械可読なレポートとして残す。リリース判定は「ローカル CI の全ジョブ green ＋ レポート」で行えるようにする。GitHub Actions のワークフローは残すが、リリースゲートの必須条件からは外す。

## 非スコープ

- セルフホストランナーの登録、Actions の billing 変更、リポジトリの公開化。
- 分散実行・キュー・Web UI・通知。単一マシンで逐次実行する。
- 既存 `.github/workflows/ci.yml` の削除や書き換え。

## 対象ジョブ（`ci.yml` と同一コマンド）

| ID | 内容 |
|---|---|
| `go` | `gofmt -l`（差分なし）→ `go build ./...` → `go vet ./...` → `go test -count=1 ./...` → `go test -race -count=1 ./...` |
| `desktop` | `desktop/frontend` で `npm ci` → `npm run build` → `desktop` で `gofmt -l` → `go build ./...` → `go vet ./...` → `go test -count=1 ./...` → Windows 実行ファイルのビルド（出力は一時ディレクトリ） |
| `frontend` | `desktop/frontend` で `npm ci` → `npm test` → `npm run check` |
| `safety` | `go test -count=1 ./internal/session ./internal/terminal ./internal/gitops ./internal/approval ./internal/run` → `desktop/frontend` で `npm ci` → `npx tsx --test --test-concurrency=1 src/newSectionApp.test.tsx src/state.test.* ...`（ci.yml の CI-D と同じファイル一覧） |

`npm ci` は同一実行内で 1 回に集約し、ジョブ間で使い回す（`node_modules` の再取得を避ける）。`go test -race` は `CGO_ENABLED=1` と gcc を前提とし、無い場合は当該ステップを `skipped`（失敗にしないが green でもない）として記録する。

## 実装

- 新規: `cmd/ci/main.go`（単一ファイル、外部依存なし）。サブコマンドは既定（全ジョブ実行）、`--list`、`--jobs go,desktop`、`--report <path>`（既定 `ci-report.json`）、`--logs <dir>`（既定 `.ci-logs`）、`--keep-going`（失敗しても後続実行）。
- 各ステップは `exec.Command` で実行し、stdout/stderr をジョブ別ログ（`.ci-logs/<job>/<step>.log`）へ、要約（コマンド・終了コード・所要秒）をレポートへ書く。
- レポート JSON: `schemaVersion`, `startedAtUtc`, `finishedAtUtc`, `commit`（`git rev-parse HEAD`、失敗時は空）, `dirty`（`git status --porcelain` が空か）, `result`（`passed` / `failed` / `incomplete`）, `jobs[]`, `steps[]`。`incomplete` は「スキップされたステップがある」「コマンドが存在しない」場合。
- 失敗時は残りのステップを停止し（`--keep-going` 指定時を除く）、終了コード 1。成功時 0、`--list` は 0。
- `.gitignore` に `ci-report.json` と `.ci-logs/` を追加。
- Windows 前提のコマンドは `npm.cmd` / `npx.cmd` を解決して実行する（`exec.LookPath`）。

## Check

1. `go run ./cmd/ci --list` が 4 ジョブと各ステップを表示。
2. `go run ./cmd/ci` が完走し、`ci-report.json` の `result` が `passed`、`jobs` が 4 件すべて `passed`、`steps` の `exitCode` が全て 0。
3. 故意の失敗注入（例: `--jobs go` の前に一時的に `go vet` を落とす編集はせず、`go test` 対象に一時ファイルを置かない）で `failed` と終了コード 1 になることを、`--jobs safety` に存在しないパスを渡す等の安全な方法で確認（実装時に判断）。
4. レポートに `commit` と `dirty` が入り、`dirty=false` の tree で実行した結果が残る。
5. `go vet ./...` / `go build ./...` / `gofmt -l cmd/ci/main.go`（空）を実行して新規コード自体の品質を確認。

## ゲートへの反映

- `docs/release-gates.json` の G-P0-G を「GitHub Actions 必須」から「独自 CI（`cmd/ci`）全ジョブ green のレポート」に再定義し、`localCiReport` フィールドに結果を記録する。Actions の run は参考情報として evidence に残す。
- `docs/archive/createcode-release-loop-2026-10.md` の完了条件・停止条件のうち Actions 前提の記述を、`cmd/ci` のレポート提出に置き換える。

## 実施結果 (2026-10-22)

- `cmd/ci/main.go` を実装し、リポジトリのコピー（`node_modules` / `dist` / `.git` を除く 44MB、`C:\Users\dev\AppData\Local\Temp\opencode\ci-verify`）で全ジョブを実行。`result: passed`、4 ジョブすべて `passed`、全ステップ `exit=0`、所要 13 分 9 秒（`startedAtUtc 2026-10-22T02:53:23Z` / `finishedAtUtc 2026-10-22T03:06:32Z`、`commit 7b0fb3f`、`dirty true`＝未 commit の `cmd/ci` と `.gitignore` を含む tree）。内訳: go 614.07s（`go test -race` 399.25s、gcc 検出済みで実走）、desktop 43.61s、frontend 59.22s、safety 72.66s。`npm ci` は 1 回だけ実行し、frontend / safety では `skipped (reused)` と記録。
- 注意: リポジトリ内で Vite の dev サーバー（`npm run dev`）が動いている間は `npm ci` が `node_modules` のネイティブバイナリ（esbuild）を掴んで `EPERM` で失敗する。dev サーバーを止めるか、上記のように `node_modules` を除いたコピーで実行する。この制約のため、作業ツリーでの最終確認はコピー上で行った。
- `go vet ./cmd/ci` / `gofmt -l`（空）/ `go run ./cmd/ci --list`（4 ジョブ 18 ステップ表示）を確認。

## 別セッションへの実装指示（貼り付け用）

> `C:\src\createcode-autonomy` で `docs/archive/custom-ci-plan-2026-10.md` を読み、その通りに `cmd/ci/main.go` を実装してください。要件: 既存の CI と同じ 4 ジョブ（go / desktop / frontend / safety）、`--list` / `--jobs` / `--report` / `--logs` / `--keep-going`、ジョブ別ログ、`ci-report.json`（schemaVersion, startedAtUtc, finishedAtUtc, commit, dirty, result, jobs, steps）、失敗時 exit 1。`.gitignore` に `ci-report.json` と `.ci-logs/` を追加。実装後に `go run ./cmd/ci --list`、`go run ./cmd/ci`（全ジョブ完走、`result: passed`）、`gofmt -l`、`go vet ./...` を実行して結果を報告してください。commit / push はしないでください。

## レビュー反映 (2026-10-22)

独立レビューの指摘を反映した。

- rontend ジョブに 
pm run build を追加（--jobs frontend 単独でも本番ビルドを検証する）。
- --keep-going は実際に失敗後も後続ステップ・後続ジョブを実行する（従来はヘルプと挙動が不一致）。
- --timeout <duration>（既定 30m、0 で無効）を追加。ステップがハングしても 124 で失敗として記録し、無限待ちしない。
- --require-clean を追加。dirty tree または commit 不明のときは 
esult: incomplete と exit 1。
- レポート出力の二重表示を解消し、レポート書き込み失敗を stderr に出す。
- スキップの扱い: 再利用した 
pm ci のみ passed を維持する。gcc 不在の 	est-race や起動不能コマンドは skipped → ジョブ incomplete（green にしない）。
- 残る既知の限界: Shell 通知の Dismiss は「現在の端末一覧に無い」ことを根拠にする。一覧取得が古い場合に備え、Dismiss は 2 段階クリック（Confirm dismiss; delivery stays unknown）にした。
