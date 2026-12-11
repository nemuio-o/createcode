# CreateCode — M8 slice: attachment render endpoint

作成: 2026-10-13 / 対象: M8（attachments） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `POST /api/v1/attachments/render` body `{cwd?,paths,prompt}` → `{rendered}`。`attach.Load`＋`attach.Render`
  でプロンプトにファイルを埋め込む。paths 必須（400）。状態を変えないため Idempotency-Key は不要。

## 2. Non-goals

- 添付のアップロード、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 更新テスト: `cmd.TestAttachmentsEndpoint` に render で content が埋め込まれることを追加。
