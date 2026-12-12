# CreateCode — M5 slice: file read/write endpoint (If-Match)

作成: 2026-10-13 / 対象: M5（fs） / ブランチ: `parallel/a`

## 0. 背景

M5 の「書込競合は If-Match→412」。fs read/write EP を追加し、ETag で楽観ロックする。

## 1. 変更（`cmd/createcode/serve.go`）

- `GET /api/v1/fs?cwd=&path=` → 生のファイル内容＋`ETag`（内容の sha256）。不在 404。
- `PUT /api/v1/fs?cwd=&path=` → body を書き込み。`If-Match` 必須（欠落 428、不一致/不在 412、`*` は強制）。
  成功時は新しい `ETag` と `{path,bytes}`。`saveJoin` で root 外・絶対・`..` を拒否（400）。8MiB 上限。
- atomic write（temp＋rename）。GET=read / PUT=write scope。

## 2. Non-goals（後続の M5）

- verify EP、git stage/commit、terminal SSE。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestFSEndpoint`（404・428・412・`*` 作成・ETag 条件付き更新・トラバーサル 400）。
