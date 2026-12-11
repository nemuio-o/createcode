# CreateCode — M8/M9 slice: doctor endpoint

作成: 2026-10-13 / 対象: M8（doctor） / ブランチ: `parallel/a`

## 1. 変更（`cmd/createcode/serve.go`）

- `GET /api/v1/doctor` → 読み取り専用の環境チェック `{checks:[{name,ok,detail?}]}`:
  `db`（Ping）、`apiKey`（設定有無）、`git`（`exec.LookPath`）。GET=read scope。

## 2. Non-goals

- support-bundle、restore、監査 actor（tool_intent.actor）の API 経由記録は別スライス。

## 3. Check

- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- 新規テスト: `cmd.TestDoctorEndpoint`（200・db check が ok）。
