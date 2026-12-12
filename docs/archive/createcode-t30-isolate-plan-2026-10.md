# T30 隔離実行環境（ID52）実装計画

作成日: 2026-10-12
対象: CreateCode リポジトリ `C:\src\createcode`（branch `review/createcode-current`）

## 目的
ID52「隔離実行環境」（P0, F0）を簡易版で実装する（docker/WSL 未導入のため、worktree＋環境サニタイズで代替）。コマンドを管理下の git worktree 内で、機密らしい環境変数を除いた環境で実行する。ローカル検証可能。

## 変更対象ファイル
- `internal/tool/bash.go` — `RunShellEnv` を共有 `runShell` に整理、`RunShellWithEnv`（明示 env で実行）を追加。`isSecretKey` / `SanitizeEnv` / `SanitizedEnv`。
- `internal/tool/env_test.go` — isSecretKey（過剰除去しない）/SanitizeEnv / RunShellWithEnv。
- `internal/worktree/worktree.go` — `AssignDetached`（分岐を作らないデタッチ worktree、同 name 再利用可）を追加。`Path` の doc 修正。
- `cmd/createcode/main.go` — dispatch に `case "isolate":`、`isolateCmd(args)`、usage/help 追記。
- `cmd/createcode/isolate_test.go`（新規）— 検証経路テスト。
- `docs/archive/createcode-t30-isolate-plan-2026-10.md`（本ファイル）。

## 仕様（`createcode isolate`）
- `createcode isolate [--cwd DIR] [--name NAME] [--keep] -- <command>`
- 管理下 worktree（`.createcode/worktrees/<name>`、既定 name `isolate`）を**デタッチ**で作成/再利用し、`--` 以降のコマンドをそこで実行。機密名の環境変数（TOKEN セグメント / SECRET / PASSWORD / PASSPHRASE / CREDENTIAL / API_KEY / PRIVATE_KEY / ACCESS_KEY）を除いた環境を子に渡す。
- 実行後 `--keep` 指定が無ければ worktree を削除（ブランチは作らないので残らない）。コマンド失敗時も削除し exit 1。
- 非 git リポジトリ / コマンド欠落 / 未知フラグ / 値欠落は exit 1。
- 注: 名前ヒューリスティックのため URL/DSN 埋め込み資格情報などは除去されない（制限として明記）。

## 手順
1. `internal/tool` を整理＋サニタイズ追加、`internal/worktree` に `AssignDetached`。
2. `isolateCmd` を main.go に追加、dispatch・usage/help 更新。
3. Check: `gofmt -l .` / `go build ./...` / `go vet ./...` / `go test -count=1 ./...`。
4. CLI スモーク: 一時 git リポジトリで `isolate -- echo` を **2 回**（既定 name）実行し両方成功・残骸なし、機密 env が子に見えないことを確認。
5. 独立レビュー → 台帳 ID52 planned→implemented / plan 追記 → コミット → push → CI 確認。

## Check 方法
- `go test -count=1 ./...` 全緑。
- 既定 name の連続実行が成功し、`git branch`/`git worktree list` に残骸が無い。子プロセスで機密変数が未設定。