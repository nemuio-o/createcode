# CreateCode — M8 slice: attachments endpoint

作成: 2026-10-13 / 対象: M8（attachments） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `GET /api/v1/attachments[?cwd=&paths=a,b]` → `{items: attach.Load(root, paths)}`
  （`internal/attach`：ワークスペース内に限定、symlink 脱出・不在・ディレクトリはエラー）。
  `paths` 必須（400）、脱出パスは 400。GET=read scope。

## 2. Non-goals

- 添付のアップロード（書き込み）、レンダリング、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestAttachmentsEndpoint`（内容取得・paths 欠落 400・脱出 400）。
