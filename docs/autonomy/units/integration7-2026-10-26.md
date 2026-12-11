# integration7: 9ブランチ統合と最終ゲート（2026-10-26）

- 作業ブランチ: `integration/nonui7`
- 基点: `origin/master` = `f181bc2`
- push 先: `master`
- push hash: `bdbc1fe9c6990e6acceb7bdf34568f42a9d1692a`（`bdbc1fe`）
- 制約: `desktop/**` と `docs/createcode-ui-acceptance-2026-10.md` は非変更。

## マージ一覧

| ブランチ | 先端 | マージコミット |
| --- | --- | --- |
| `unit/search` | `6851eec` | `e7ea8be` |
| `unit/cost` | `a86bdd6` | `f4baa16` |
| `unit/logs` | `91ba774` | `69825c7` |
| `unit/denynorm` | `44dad83` | `640477f` |
| `unit/shutdown` | `f6e481d` | `50f4b52` |
| `unit/sanitize` | `5d30275` | `c7daec0` |
| `unit/editanchor` | `1f386c0` | `663672f` |
| `unit/mcpadd` | `5f04006` | `00e4570` |
| `unit/extdir` | `a603cb6` | `a5a6386` |

## 競合解消

- `internal/session/store.go`（`unit/cost` マージ時）: 検索 FTS の migration を v9 のまま残し、
  usage の `tokens_unknown` 列追加を v10 に繰り上げて両立。検索と usage 集計の両方を保持。
- `cmd/openapi-gen/main.go` / `docs/openapi.json`（`bdbc1fe`）: session search を generator に追記して
  OpenAPI を再生成し、同期テストを緑にした。

## ゲート結果

| ゲート | 結果 | 秒 |
| --- | --- | --- |
| `git status --porcelain` | 空 | - |
| `go vet ./...` | exit 0 | 1.7 |
| `go test ./internal/... -count=1 -timeout=1800s` | exit 0 | 54.1 |
| `go test ./cmd/createcode -count=1 -timeout=1800s` | exit 0 | 296.9 |
| `go run ./cmd/ci` | passed（go 1021.38 / desktop 57.74 / frontend 70.07 / safety 55.72） | 1206.3 |
| `git diff --stat origin/master -- desktop docs/createcode-ui-acceptance-2026-10.md` | 空 | - |
| `git diff --check` | 空 | - |

## flaky

- なし。全ゲートが初回実行で成功し、再実行は行っていない。

## 未統合

- `unit/model` / `unit/filehist` / `unit/auditwire` / `unit/nudge` / `unit/cancelretry` / `unit/keypool` は
  方針どおり別統合で扱う。

## push

- `origin/master` を `f181bc2` から `bdbc1fe` へ fast-forward push。
- 本証跡は docs のみの追加コミットとして再度 push する（CI 対象外）。
