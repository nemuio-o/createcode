# integration8: 11ブランチ統合と最終ゲート（2026-10-26）

- 作業ブランチ: `integration/nonui8`
- 基点: `origin/master` = `477f6f6`
- push 先: `master`
- push hash: `c4a38e13cbc13dec08499af9e6ff87b86ebaa4b8`（`c4a38e1`）
- 制約: `desktop/**` と `docs/createcode-ui-acceptance-2026-10.md` は非変更。
- 除外: `unit/plangate`（進行中のため別統合）。

## マージ一覧

| # | ブランチ | 先端 | マージコミット |
| --- | --- | --- | --- |
| 1 | `unit/cancelretry` | `5748f58` | `8152a83` |
| 2 | `unit/nudge` | `eb4d886` | `ae5c332` |
| 3 | `unit/filehist` | `3f2a68b` | `79732cf` |
| 4 | `unit/keypool` | `a56cc90` | `d2185e8` |
| 5 | `unit/release` | `6c84daf` | `9384897` |
| 6 | `unit/planmd` | `9d073f6` | `15f32e0` |
| 7 | `unit/model` | `dcd79c0` | `44406e1` |
| 8 | `unit/auditwire` | `0914c0e` | `8254130` |
| 9 | `unit/mcpoauth` | `9805f26` | `dfb0241` |
| 10 | `unit/dpapi` | `82051f7` | `8c28388` |
| 11 | `unit/gomodcache` | `0d69b40` | `b51b76e` |

各マージ後に `go build ./...` と `go vet ./...` を実行し、すべて exit 0。競合解消ファイルは
改行を LF に正規化した `gofmt -l` が空であることを確認した。

## 競合解消

- `internal/tool/workspace.go`（`unit/filehist`）: 外部ディレクトリ許可（`external` フィールド、
  `NewWorkspaceFor`）と、操作種別付きチェックポイント（`beforeWriteOp` / `recordBeforeOp`）を両立。
  `filepath.IsLocal` のガードも維持。
- `internal/provider/{anthropic,gemini,openai,stream}.go`（`unit/keypool`）: キーリングによる
  ローテーションを採用しつつ、`cancelretry` の `statusError` / `ErrRateLimited` と `ctx.Err()` の
  キャンセル判定を維持。最終エラーは `keyError` でラップし、試行回数を保持。
- `cmd/createcode/main.go` / `serve.go`（`unit/model`）: モデル解決の優先順位
  （config < agent < session < flag < env）と `resolveModelID` を統合。ワークスペースは
  `NewWorkspaceFor(cwd, cfg.Profile)` を使い、プロファイル付き外部ディレクトリを維持。
- `cmd/createcode/mcp.go` / `mcp_test.go`（`unit/mcpoauth`）: `mcp add/remove` と `mcp auth` を
  併存。`--scope` は `auth` のときだけ認証スコープとして解釈し、`add/remove` のスコープ指定を
  壊さないよう分岐。`--no-browser` / `--code` / `--client-id` も auth 専用として維持。
- `internal/config/secrets.go`（`unit/keypool` × `unit/dpapi`）: キープール名（`provider#N`）は
  平文キー名のまま、値だけを DPAPI でエントリ単位に暗号化する `writeSecrets` ブリッジを追加。
  復号できないエントリは暗号文を保持したままにし、別プロファイルの資格情報を破壊しない。
- `cmd/createcode/auth.go` / `auth_test.go`（`unit/dpapi`）: `auth list` はプロバイダ単位の
  キープール表示と、復号不能エントリの `unreadable` 表示を併記。両ブランチのテストを残した。
- `internal/tool/fs.go`（`unit/gomodcache`）: 読み取りは `ResolveRead` / `AllowedReadPath` を
  使用。書き込み系はユニット文書どおり `Resolve` のままにして、ツールチェーンキャッシュへの
  書き込みを拒否。
- `docs/openapi.json`: `go run ./cmd/openapi-gen` で再生成（164 paths / 205 operations）。
  generator 未登録の一部詳細説明は簡素化されたが、全ブランチのルート集合を含む。

## ゲート結果

| ゲート | 結果 |
| --- | --- |
| `go vet ./...` | exit 0 |
| `go test ./internal/... -count=1 -timeout=1800s` | 2回実行。下記 flaky 以外は ok |
| `go test ./cmd/createcode -count=1 -timeout=1800s` | ok（296.2s） |
| `go run ./cmd/ci` | passed（go 1062.91s / desktop 55.28s / frontend 68.60s / safety 53.84s） |
| `git diff --stat origin/master -- desktop docs/createcode-ui-acceptance-2026-10.md` | 空 |
| `git diff --check` | 空 |

## flaky（単体再実行のみ）

- 1回目の `go test ./internal/...`: `internal/githubflow` の
  `TestFileStoreClaimIsExclusiveAcrossInstances` が Windows のロックファイル競合で
  `Access is denied`。単体再実行は pass。
- 2回目の `go test ./internal/...`: `internal/run` の
  `TestConcurrentAdoptOnlyOneWorker` が同時 adopt 0 回で失敗。単体再実行と
  `go test ./internal/run -count=1` は pass。
- 指示どおり同一スイートの3回目実行は行っていない。上記以外のパッケージは2回とも ok。

## 未統合

- `unit/plangate`（進行中のため方針どおり除外）。
- 上記11ブランチ以外は本統合の対象外。

## push

- `origin/master` を `477f6f6` から `c4a38e1` へ fast-forward push。
- 本証跡は docs のみの追加コミットとして再度 push する。
