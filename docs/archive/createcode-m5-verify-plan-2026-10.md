# CreateCode — M5 slice: verify endpoint

作成: 2026-10-13 / 対象: M5（verify） / ブランチ: `parallel/a`

## 0. 背景

M5 に verify EP がある。`tool.RunShell`（cross-platform）でコマンドを実行し、出力と成否を返す。

## 1. 変更（`cmd/createcode/serve.go`）

- `POST /api/v1/sessions/{id}/verify` body `{cwd, command}`:
  `tool.RunShell(ctx, cwd or サーバ cwd, command)` を実行し `{isError, output}` を返す。
  command 必須（400）、実行エラーは 500。POST=write scope。

## 2. Non-goals（後続）

- terminal SSE（プロセス出力のストリーミング。shell 差異のため別スライス）。
- M6（agents/projects/settings 等）。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestVerifyEndpoint`（echo → isError=false・出力、exit 1 → isError=true、空 command 400）。
