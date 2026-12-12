# CreateCode — M8 slice: voice endpoint

作成: 2026-10-13 / 対象: M8（voice） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `POST /api/v1/voice` body `{cwd?,text,out?}`: `CREATECODE_VOICE_CMD` のコマンド（`{text}`/`{out}` を置換）を
  `tool.RunShellWithEnv`（SanitizedEnv）で実行。`out` 既定は `<cwd>/voice.out`。応答 `{isError,output,out}`。
  未設定は 501、text 必須 400、Idempotency-Key 必須。write scope。TTS は外部コマンドに委譲。

## 2. Non-goals

- TTS の内蔵実装、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestVoiceEndpoint`（echo 委譲）／`TestVoiceUnconfigured`（501）。
