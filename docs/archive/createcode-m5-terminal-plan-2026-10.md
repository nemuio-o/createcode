# CreateCode — M5 slice: terminal SSE endpoint

作成: 2026-10-13 / 対象: M5（terminal） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `POST /api/v1/terminal` body `{cwd?,command}` → コマンドを実行し、出力を行単位で `data:` SSE として送出、
  末尾に `event: exit`（`{"isError":bool}`）。シェルは `cmd /c`（Windows）/`sh -c`（その他）。command 必須 400。
  実行は `os/exec`（シェル経由）で、`cwd` 既定はサーバ cwd。write scope。

## 2. Non-goals

- 真のリアルタイム PTY（出力は完了後にストリーム）、対話入力、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestTerminalEndpoint`（echo → data 行＋exit isError=false）。
