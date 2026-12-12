# GAP-05: MCP resources / prompts の公開

日付: 2026-10-24 / branch: `unit/mcpres` / base: `1debdf8`

## 目的

CreateCode の MCP 面を tools 専用から広げ、クライアントが resources / prompts を列挙・取得できるようにする。UI（`desktop/**`, `docs/createcode-ui-acceptance-2026-10.md`）は変更しない。

## 変更ファイル

- `internal/mcp/publish.go`（新規）: JSON-RPC 2.0 の `initialize`, `ping`, `resources/list`, `resources/read`, `resources/templates/list`, `prompts/list`, `prompts/get`。単発・バッチ・notification を扱う。URI 解決、パス逸脱拒否、JSON/blob コンテンツ、`-32602` / `-32601` / `-32603` を実装。
- `internal/mcp/publish_test.go`（新規）: 各メソッド、未知 URI、パス逸脱、空リスト、バッチ、バイナリ、未知メソッド。
- `cmd/createcode/serve_mcp_publish.go`（新規）: `POST /mcp` の Publisher。セッション、エージェント定義、モデル、ワークスペースファイル、スキル/テンプレートの prompts を供給。
- `cmd/createcode/serve_mcp_publish_test.go`（新規）: 実ストア + `httptest` で resources/prompts、read スコープ、一時ワークスペース所有、DB バックアップ拒否、tools 非回帰。
- `cmd/createcode/serve.go`: `/mcp` ルート追加。`POST /mcp` は読み取り専用なので read スコープを要求。
- `cmd/createcode/workspace_authorization.go`: `requireWorkspaceSession` から判定本体を `checkWorkspaceSession` に抽出（HTTP 応答なしで MCP から再利用）。

## 仕様

- transport: stateless Streamable HTTP。`POST /mcp` に単発またはバッチの JSON-RPC を送る。notification は HTTP 202。SSE ストリームとセッション ID は持たない。
- capabilities: `resources`（subscribe/listChanged=false）と `prompts`（listChanged=false）。`tools` は公開しない。
- resources: `createcode://agents`, `createcode://models`, 可視セッションの `createcode://sessions/{id}`。
- templates: `createcode://sessions/{id}`, `createcode://sessions/{id}/messages`, `createcode://files/{path}`。
- files: `os.OpenRoot` + 相対パス正規化でワークスペース内に限定。`..` / 絶対パス / ドライブ / UNC / NUL を拒否。既存 FS API と同じ DB バックアップ分類を非 admin に拒否。テキストは UTF-8 のとき `text`、それ以外は base64 `blob`。
- prompts: `skill.DiscoverWorkspace` の `$ARGUMENTS` / `$1..$9`、`tasktpl` の `{{key}}` を引数として列挙。`skill:<name>` / `template:<name>` で公開し、未指定プレースホルダはそのまま残す。
- 認可: 既存の bearer/API token・scope・origin guard をそのまま通す。`POST /mcp` は read スコープ。一時ワークスペースは所有者 subject と `sessionID` を要求。セッション資源は一時セッションの所有者のみ読める。不明・権限外 URI は `-32602` にして存在を漏らさない。

## コマンドと結果

- `gofmt -l`（変更 6 ファイル）: 出力なし
- `go build ./...`: 成功
- `go vet ./...`: 終了コード 0、指摘なし
- `go test ./internal/mcp -count=1`: ok 4.249s
- `go test ./cmd/createcode -count=1 -timeout=900s`: ok 317.112s
- 変更ファイルの BOM なし / CRLF なしをバイト検査で確認

独立レビュー（別コンテキスト）で、`?cwd=` を他 subject の一時ワークスペースに向けた `agents` / `prompts` の読み取り、バッチの `-32700`、バイナリの text 化を指摘され、すべて修正した。指摘に対応する回帰テストも追加した。

## 未実装

- `/mcp` は resources / prompts のみ。`tools/list` / `tools/call` は `-32601`。
- SSE ストリーム、`Mcp-Session-Id`、resources の subscribe、変更通知は未対応。
- `resources/list` のセッション列挙は先頭 200 件まで。それ以前のセッションも `createcode://sessions/{id}` で直接読めるが、列挙カーソルは未実装。
- UI / CLI からの MCP クライアント接続設定は未追加（サーバー面のみ）。

## 次の一手

- クライアント側の接続設定と、Agent からの resources / prompts 利用経路。
- 必要になった時点で `resources/list` のカーソルと SSE を追加。
- tools を MCP 経由で公開する場合は、既存の承認・監査・冪等性の境界を再利用する。
