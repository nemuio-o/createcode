# integration11: CI の flaky 再試行を master へ

- 作業ブランチ: `integration/nonui11`
- 基点: `origin/master` = `3baae5e`
- マージ対象: `unit/ciretry` (`cd7578d`) のみ
- マージコミット: `34b3547` (`Merge branch 'unit/ciretry' into integration/nonui11`)
- push 先: `master`
- push hash: `34b3547`（統合マージコミット。証跡コミットはこの直後）

## 競合と解消

- 競合なし。`ort` で自動マージ。
- 変更は `cmd/ci/main.go`、`cmd/ci/main_test.go`、`docs/autonomy/units/ci-flaky-retry-2026-10-26.md` のみ。
- `cmd/ci/main.go` の手動解消は不要だった。

## マージ後の確認

- `gofmt -l cmd/ci/main.go cmd/ci/main_test.go`: 出力なし
- 変更ファイルに CRLF / BOM の混入なし
- `desktop/**` と `docs/createcode-ui-acceptance-2026-10.md` は変更なし

## 最終ゲート

| ゲート | 結果 |
| --- | --- |
| `go vet ./...` | exit 0 |
| `go test ./internal/... -count=1 -timeout=1800s` | ok（失敗パッケージ `internal/sandbox` を1回だけ再実行して ok） |
| `go test ./cmd/createcode -count=1 -timeout=1800s` | ok（315.877s） |
| `go run ./cmd/ci` | passed（go 1248.13s / desktop 61.52s / frontend 79.67s / safety 61.50s） |
| `node scripts/check-licenses.mjs` | exit 0（OK, no AGPL/GPL） |
| `git diff --stat origin/master -- desktop docs/createcode-ui-acceptance-2026-10.md` | 空 |
| `git diff --check` | 空 |

### internal テストの再実行

1 回目の `go test ./internal/...` で `internal/sandbox` の
`TestKillOnCloseKillsChildTree` が次の理由で失敗した。

```text
--- FAIL: TestKillOnCloseKillsChildTree (0.18s)
    run_windows_test.go:122: parse pid: strconv.Atoi: parsing "": invalid syntax
```

`go test ./internal/sandbox -count=1 -timeout=1800s` を1回だけ再実行し、ok（2.894s）。

## CI レポートの flakyPackages

`go run ./cmd/ci` は pass し、新しい flaky 再試行が実際に発火した。
`ci-report.json` の `flakyPackages` は空ではなく、次の1件だった。

```json
[
  {
    "package": "github.com/nemuio-o/createcode/internal/githubflow",
    "tests": [
      "TestFileStoreClaimIsExclusiveAcrossInstances"
    ],
    "firstError": "githubflow_test.go:557: claim: open C:\\Users\\dev\\AppData\\Local\\Temp\\TestFileStoreClaimIsExclusiveAcrossInstances4106954660\\001\\processed.json.lock: Access is denied."
  }
]
```

レポート全体は `result: passed`、`flaky: true`。go ジョブは `status: passed`、
`flaky: true`、test ステップは `exitCode: 0`、`flaky: true`、
`note: "flaky: passed after retrying github.com/nemuio-o/createcode/internal/githubflow"`。

`.ci-logs/go/04-test.log` の末尾で、失敗パッケージだけが1回再実行されたことを確認した。

```text
--- retry: 1 package(s), one attempt each ---
$ go test github.com/nemuio-o/createcode/internal/githubflow -count=1

ok  	github.com/nemuio-o/createcode/internal/githubflow	0.768s
```

## 未解決

- なし。
- 既知 flaky として `internal/sandbox`（Windows プロセス終了系）と
  `internal/githubflow`（一時ディレクトリの lock が Access is denied）が残るが、
  CI の再試行で pass 扱いになった。
