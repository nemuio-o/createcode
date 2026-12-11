# CI: 既知 flaky の1回再試行（2026-10-26）

- ブランチ: `unit/ciretry`（base `origin/master`）
- 対象: `cmd/ci` の go ジョブ（`gofmt` / `build` / `vet` / `test` / `test-race`）
- 非対象: `desktop/**`、`.github/workflows/ci.yml` のジョブ構成

## 背景

`go run ./cmd/ci` の go ジョブが、Windows のプロセス終了系テスト
（`internal/run` / `internal/terminal` / `internal/agent`）の一時的な失敗で赤になり、
統合の push が止まる事象が繰り返し起きていた。個別に再実行すると通るため、
CI 側で失敗パッケージだけを1回再試行し、flaky を記録して pass 扱いにする。

## 判定規則

1. 再試行の対象は go ジョブの `test` と `test-race` のみ。他のジョブ・ステップは従来どおり。
2. ステップが失敗したら、そのログから失敗パッケージを抽出する。
   - `FAIL\t<pkg>\t<seconds>` / `FAIL\t<pkg> [build failed]` の `<pkg>`
   - 失敗テスト名は `--- FAIL: TestName (0.00s)` から取得する
3. 抽出したパッケージそれぞれを **1回だけ** `go test <pkg> -count=1` で再実行する。
   - `test-race` の再実行は race 検査を落とさないよう `-race -timeout=1200s` を付ける。
   - `./...` は再実行しない。失敗パッケージだけを対象にする。
4. 全パッケージが再実行で通った場合:
   - ステップの `exitCode` を 0、`flaky` を true にし、ジョブも `flaky: true` にする。
   - レポートの `flakyPackages` に `package` / `tests` / `firstError` を記録する。
   - ジョブは pass 扱い。終了コードは 0。
5. 1パッケージでも再実行で落ちた場合:
   - その他の失敗パッケージも1回ずつ再実行したうえで、ステップとジョブは fail のまま。
   - `flakyPackages` には何も記録しない。終了コードは 1。
6. 失敗パッケージをログから抽出できない場合（パッケージ要約より前に落ちた等）は再試行せず fail。
7. `--no-retry` を付けると再試行を完全に無効化する（CI の厳格モード）。

## レポート形

`flakyPackages` は flaky がない場合も空配列で出力する。`flaky` / ステップの
`flaky` は true の場合だけ出力する。

```json
{
  "schemaVersion": 1,
  "result": "passed",
  "flaky": true,
  "flakyPackages": [
    {
      "package": "github.com/nemuio-o/createcode/internal/flaky",
      "tests": ["TestFlaky"],
      "firstError": "flaky_test.go:12: first run failed"
    }
  ],
  "jobs": [
    {
      "id": "go",
      "status": "passed",
      "flaky": true,
      "steps": [
        {
          "name": "test",
          "exitCode": 0,
          "flaky": true,
          "note": "flaky: passed after retrying github.com/nemuio-o/createcode/internal/flaky"
        }
      ]
    }
  ]
}
```

`firstError` は失敗パッケージの最初の診断行（`_test.go:` 行、または build の
`# pkg` に続くコンパイルエラー行）。診断行が取れない場合は失敗テスト名から生成する。

## テスト

`cmd/ci/main_test.go` に、1回目だけ失敗するフェイク `go` ラッパ（Windows は
`go.cmd`、Unix は `go`）を作るテストを追加した。外部ネットワークは使わない。

- `TestRetrySuccessMarksFlaky`: 初回失敗 → 失敗パッケージだけ再実行 → pass /
  `flaky: true` / `flakyPackages` の内容 / 再実行引数（`./...` を付けない）を検証。
- `TestRetryFailureStaysFailed`: 再実行も失敗するフェイクで fail のまま、
  flaky を記録せず、再実行が1回だけであることを検証。
- `TestNoRetryDisablesRetry`: `retry` 無効時に初回失敗だけで終わり、再実行しないことを検証。
- `TestNoRetryFlagEndToEnd`: `cmd/ci` を実際にビルドし、フェイク `go` を PATH に置いて
  `-jobs go --no-retry` を実行。終了コード 1、`flakyPackages: []`、test 1回だけを検証。
- `TestReportIncludesFlakyPackages`: レポート JSON の `result` / `flaky` /
  `flakyPackages` / ジョブ・ステップの `flaky` と `exitCode` を検証。

## 検証

作業ツリー（Windows amd64, Go 1.27.0）で実行。

| コマンド | exit | 要点 |
|---|---|---|
| `gofmt -l cmd/ci/main.go cmd/ci/main_test.go` | 0 | 出力なし |
| `go vet ./...` | 0 | 指摘なし |
| `go test ./cmd/ci -count=1` | 0 | ok 3.339s |

変更ファイルに CRLF / BOM は混入していない。`desktop/**` は変更していない。

## 残る制約

- 再試行は1回だけ。2回目以降の再試行や、失敗パッケージの選択的な追加再試行はしない。
- 再試行の単位はパッケージ。同じパッケージ内の複数テストを個別に再実行はしない。
- `go test` の並列出力が混在した場合、`--- FAIL:` のテスト名と `FAIL <pkg>` の
  対応がずれる可能性がある。パッケージの再実行対象自体は `FAIL <pkg>` 行から取る。
- 失敗パッケージをテキストログから特定できないケースは再試行しない（安全側で fail）。
- `test-race` の再実行は race 検査を維持するため `-race` 付き。仕様の最小形
  `go test <pkg> -count=1` に加えて元ステップの検査条件を保持している。
- `.github/workflows/ci.yml` は `go test` を直接呼ぶ構成のままで、`cmd/ci` の
  再試行は GitHub Actions 側では有効にならない。必要なら別単位で workflow を
  `go run ./cmd/ci` に切り替える。
- flaky の履歴はレポートとログに残るだけで、既知 flaky の台帳や自動起票はない。
