# CreateCode — M7/M8 slice: aggregate usage endpoint

作成: 2026-10-13 / 対象: M7/M8（usage） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `GET /api/v1/usage` → `{totalIn, totalOut, items:[{sessionID,tokensIn,tokensOut}]}`。
  `session.ListSessions` の tokens を集計。GET=read scope。

## 2. Non-goals

- 期間フィルタ・モデル別内訳、破壊的な DB restore。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestUsageEndpoint`（totalIn 3/totalOut 4・1 セッション）。
