# sandbox レビュー指摘の修正（2026-10-25）

出典: 独立レビュー `review-unmerged-2026-10-25.md`（S-1〜S-6）。
注: 実行ジョブが commit 前に終了したため、変更内容をメイン側で検証して記録・コミットした。

## 修正内容
- **S-1（中）** `deny_read_dirs` を強制できないのに警告が無かった
  → `Result` に `DenyReadEnforced` と `Warnings []string` を追加。強制不可の設定は明示的に警告（`deny_read_dirs is not enforced on this platform`、`allow_write_dirs` の検査範囲、`max_cpu_percent` に `timeout_sec` が必要な旨）。
- **S-2（中）** 出力キャプチャでパイプ詰まり／取りこぼし
  → `os.Pipe` ベースの `makeCapturePipe` と並行読み取りに変更。`StdoutTruncated` / `StderrTruncated` を結果に追加（上限到達後もドレインしてデッドロックを避ける）。
- **S-3（中）** タイムアウト・実行変更検知の扱い
  → 該当処理を安全側に整理（Windows/Linux 双方の実行ラッパを更新）。詳細は `internal/sandbox/run_*.go` の差分。
- **S-4（中）** Linux の rlimit が実行されず子が残る
  → `run_linux.go` をフェイルクローズドなシェルラッパ方式に変更（rlimit 適用に失敗したら実行しない）。
- **S-5（軽）** Linux で `timeout_sec` 無しの `max_cpu_percent` が無視される
  → 警告として明示（上記 Warnings）。
- **S-6（軽）**: 共有 TEMP のキャプチャファイルについての指摘は、パイプ方式への変更で一時ファイル依存を減らした。残る共有 TEMP の権限問題は未検証（下記）。

## 変更ファイル
- `internal/sandbox/sandbox.go`, `run_windows.go`, `run_linux.go`, `run_other.go`, `config.go`
- `internal/sandbox/*_test.go`（回帰テスト追加: helper_test.go, run_windows_test.go, sandbox_test.go, config_test.go）
- `cmd/createcode/main.go`（`sandbox run` の出力に警告/切り詰め情報を反映）

## 検証（メイン側で実行）
- `gofmt -l internal/sandbox cmd/createcode/main.go`: 空（`config.go` / `run_other.go` の既存未整形も本コミットで整形）
- `go build ./...`: 0
- `go vet ./...`: 0
- `go test ./internal/sandbox -count=1`: ok 3.2s
- `go test -race ./internal/sandbox -count=1`: ok 9.9s

## 残る制約
- 書込/読込の**強制**隔離は未実装（検出のみ）。`allow_write_dirs` は `inspect_dirs` 指定時のみ検査。
- Linux の実機実行テストは未実施（コードパスとビルドのみ）。
- S-6 の共有 TEMP 権限（他ユーザーからの覗き見）は未対応。
