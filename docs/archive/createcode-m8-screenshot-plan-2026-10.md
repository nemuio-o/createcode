# CreateCode — M8 slice: screenshot endpoint

作成: 2026-10-13 / 対象: M8（screenshot） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `POST /api/v1/screenshot` body `{cwd?,url,out?}`: `CREATECODE_SCREENSHOT_CMD` のコマンド（`{url}`/`{out}` を
  置換）を `tool.RunShellWithEnv`（SanitizedEnv）で実行。`out` 既定は `<cwd>/screenshot.png`。応答
  `{isError,output,out}`。未設定は 501、url 必須 400、Idempotency-Key 必須。write scope。
  OS 依存のキャプチャは外部コマンドに委譲（headless browser 等）。

## 2. Non-goals

- 画像取得の内蔵実装、voice、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestScreenshotEndpoint`（echo 委譲で url を出力）／`TestScreenshotUnconfigured`（501）。
