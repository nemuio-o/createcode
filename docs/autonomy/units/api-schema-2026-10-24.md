# Unit API schema 具体化（2026-10-24）

## 目的

`docs/openapi.json` の主要レスポンスに残っていた汎用 object を、serve の実装が実際に encode/decode する構造体の JSON タグから具体化する。対象は統合済みの share / diagnostics / questions / update / rewind / MCP publish。

作業ブランチ `unit/apispec` は当初 `6618b21`（origin/master）だったが、対象 API は `integration/nonui2`（`25ba24c`）にのみ存在したため、空ブランチを同ブランチへ fast-forward してから実装した。今回のコミットは `25ba24c` に対する 1 コミット。

## 対象と schema 化したフィールド数

26 schema / 85 properties。すべて実装の構造体タグに由来する。

| 領域 | schema | properties |
| --- | --- | --- |
| shares | ShareMessage, ShareDiffFile, ShareDiffSummary, ShareSnapshot, ShareEntry, ShareListResponse, ShareCreateRequest, ShareCreateResponse, ShareRevokeResponse | 29 |
| diagnostics | DiagnosticVersion, DiagnosticCheck, DiagnosticReport | 11 |
| questions | QuestionOption, Question, PendingQuestion, QuestionsResponse, QuestionAnswerRequest, QuestionAnswerResponse | 14 |
| update | UpdateEntry, UpdatesResponse | 6 |
| rewind | CheckpointChange, RewindRequest, RewindResult | 14 |
| MCP | MCPRequest, MCPError, MCPResponse | 11 |

- `GET /api/v1/shares` → `ShareListResponse`
- `POST /api/v1/shares` → `ShareCreateRequest` / `ShareCreateResponse`
- `DELETE /api/v1/shares/{token}` → `ShareRevokeResponse`
- `GET /share/{token}` → `ShareSnapshot`（`application/json`）と `text/markdown`、`410 Gone` を追加
- `GET /api/v1/diagnostics` → `DiagnosticReport` / `DiagnosticCheck` / `DiagnosticVersion`（`text/plain` も併記）
- `GET /api/v1/questions` → `QuestionsResponse`
- `POST /api/v1/questions/{id}/answer` → `QuestionAnswerRequest` / `QuestionAnswerResponse`
- `GET /api/v1/updates` → `UpdatesResponse` / `UpdateEntry`
- `POST /api/v1/sessions/{id}/rewind` → `RewindRequest` / `RewindResult` / `CheckpointChange`
- `POST /mcp` → `MCPRequest` / `MCPResponse` / `MCPError`（単体・batch を `oneOf` で表現）

共通の Bearer / Problem+json エラーは既存の生成器の仕組みをそのまま使い、対象 API にページングは無いためページング schema は追加していない。

## 変更ファイル

- `cmd/openapi-gen/main.go`: 対象 operation の request/response schema、複数 content type 対応、`410 Gone`
- `docs/openapi.json`: 生成器で再生成
- `cmd/createcode/serve_openapi_schema_test.go`（新規）: schema の properties / required を実装構造体の JSON タグと reflect で照合
- `cmd/createcode/serve_share.go`, `internal/share/share.go`: 匿名 map を共有の request/response 型へ
- `cmd/createcode/serve_questions.go`: 回答 request/response 型を追加
- `cmd/createcode/serve.go`: updates の response 型を追加
- `cmd/createcode/serve_rewind.go`: rewind の request 型を追加
- `internal/mcp/publish.go`: JSON-RPC request/response/error を型付きにし、schema と一致させた

## コマンドと結果

- `go run ./cmd/openapi-gen` を 2 回実行: どちらも `wrote docs/openapi.json (155 paths, 192 operations)`、SHA-256 は両回 `DEA292471459826674E5960FCDF3A6C52345D61292484E6B611B54E499764767` で一致。
- `gofmt -l <変更 Go ファイル>`: 出力なし。
- `go vet ./...`: 出力なし（0 件）。
- `go test ./cmd/createcode -run 'OpenAPI|RouteTable' -count=1 -timeout=300s`: `ok github.com/nemuio-o/createcode/cmd/createcode 2.830s`。
- `go test ./internal/mcp ./internal/share ./internal/diagnostics ./internal/rewind -count=1 -timeout=300s`: すべて `ok`（rewind はテストなし）。
- `go test ./cmd/createcode -count=1 -timeout=900s`: `ok github.com/nemuio-o/createcode/cmd/createcode 193.646s`。
- 変更ファイルの CRLF / BOM: なし（LF・BOM なしを確認）。

## 未実装・限界

- 仕様書の `GET /api/v1/update` は実装・ルート表に合わせて `GET /api/v1/updates` として具体化した。
- `/mcp` の 202（通知、本文なし）は operation の説明に留め、レスポンス定義は 200 の単体/batch JSON-RPC のみ。
- JSON-RPC の `params` / `result` は最小形として任意 JSON（`additionalProperties: true` / 空 schema）に留めた。method ごとの result schema は未定義。
- `/share/{token}` の `format` は実装が `json` 以外を markdown 扱いにするため、enum は `markdown|json` とした。
- `desktop/**` と UI 受入ドキュメントは変更していない。
