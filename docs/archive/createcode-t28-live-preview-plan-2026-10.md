# T28 ライブプレビュー（ID54）実装計画

作成日: 2026-10-12
対象: CreateCode リポジトリ `C:\src\createcode`（branch `review/createcode-current`）

## 目的
ID54「ライブプレビュー」（P1, F5）を実装する。既存の `devserver`（ID53, 検出のみ）を拡張し、検出した開発サーバーをバックグラウンド起動してポートの疎通を待ち、プレビュー URL（`http://localhost:<port>`）を返す。ローカルで検証可能（プロセス起動＋ポート検出）。

## 変更対象ファイル
- `internal/devserver/devserver.go` — `Server.PreviewURL()`、`ShellCommand()`（OS 別シェルラップ）、`WaitPort()`（TCP 疎通待ち）、`Start()`（バックグラウンド起動）。
- `internal/devserver/devserver_test.go` — PreviewURL、ShellCommand（現 OS 分岐）、WaitPort（起動中リスナー/タイムアウト）。
- `cmd/createcode/main.go` — `devserver` コマンドに `--serve` / `--preview` / `--port N` / `--timeout SEC` を追加。
- `docs/archive/createcode-t28-live-preview-plan-2026-10.md`（本ファイル）。

## 仕様（`createcode devserver` 拡張）
- 既存: 検出結果の表示（`--cwd` / `--json`）は維持。
- `--port N`: 検出ポートを上書き（検出できない場合は要 `--command` は今回スコープ外。N 未指定で検出ポートも無ければエラー）。
- `--serve`: 検出した `Command` をバックグラウンド起動（出力は `<cwd>/.createcode-devserver.log`）。起動 PID とログ場所を表示。
- `--preview`: `http://localhost:<port>` を表示し、`--timeout`（既定 30s）までポートの疎通を待つ。疎通しなければエラー。
- `--serve --preview`: 起動してから疎通を待ち、URL を表示（典型的な使い方）。
- ポート未確定（0）での `--serve`/`--preview` はエラー。
- プロセスは `createcode` 終了後も残す（デタッチ）。停止は別途（OS のプロセス管理）。

## 手順
1. `internal/devserver` に PreviewURL/ShellCommand/WaitPort/Start を追加＋テスト。
2. `devserver` コマンドにフラグを追加。
3. Check: `gofmt -l .` / `go build ./...` / `go vet ./...` / `go test -count=1 ./...`。
4. CLI スモーク: 一時ディレクトリに `package.json`（`dev` スクリプト + ポート）を置き、`devserver` / `devserver --preview --port <開いているN>` を確認（起動系はローカルのみ）。
5. 独立レビュー → 台帳 ID54 planned→implemented / plan 追記 → コミット → push → CI 確認。

## Check 方法
- `go test -count=1 ./...` 全緑（WaitPort は in-process リスナーとタイムアウトで検証）。
- `createcode devserver --preview --port 8788`（oc-remote が待受中）で URL 表示と疎通成功。