# CreateCode — M8 slice: updates / release-notes endpoint

作成: 2026-10-13 / 対象: M8（update） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `GET /api/v1/updates[?path=]` → `{current, apiVersion, notes}`。`notes` は CHANGELOG（既定 `CHANGELOG.md`、
  `?path=` で指定）を `internal/release.ParseChangelog` で解析。ファイル不在でも 200＋空 notes。
  GET=read scope。`internal/release` に初の呼び出し元を与える。

## 2. Non-goals

- ネットワーク越しの最新版取得・自動更新。破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestUpdatesEndpoint`（不在で空 notes・CHANGELOG 解析で 1 件）。
