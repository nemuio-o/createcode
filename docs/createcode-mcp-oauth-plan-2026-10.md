# MCP OAuth（P2）実装計画 2026-10

## 目的

HTTP / SSE の MCP サーバーが `401 Unauthorized` を返す場合に、MCP 仕様（2025-06-18 Authorization）に沿って OAuth 2.1 でトークンを取得・保存・更新し、`Authorization: Bearer` を付けて再試行できるようにする。現状は `internal/mcp/http.go:142` が「authentication required; OAuth is not configured」で失敗する。

v1 は CLI（`createcode mcp login|logout`）で完結させる。設定 UI のログインボタンは v2（別計画）。

## 仕様根拠（一次情報）

- MCP 2025-06-18 Authorization: <https://modelcontextprotocol.io/specification/2025-06-18/basic/authorization>
  - 401 の `WWW-Authenticate` から `resource_metadata` を読み、RFC 9728 Protected Resource Metadata → RFC 8414 AS Metadata の順に discover する（MUST）。
  - Dynamic Client Registration（RFC 7591）を SHOULD。非対応 AS は手動 client_id 入力が必要。
  - PKCE は MUST（S256）。`resource`（RFC 8707）を authorize / token の両方に MUST。
  - redirect URI は loopback（`http://127.0.0.1:<port>/...`）か HTTPS のみ。`state` の検証を SHOULD。
  - access token は毎リクエスト `Authorization: Bearer`、クエリ文字列には入れない。
- 参考: RFC 9728, RFC 8414, RFC 7591, RFC 8707, OAuth 2.1 draft-13。

## 変更対象ファイル

- `internal/mcp/oauth.go`（新規）: discovery / DCR / PKCE / token exchange / token store / refresh。
- `internal/mcp/oauth_protector_windows.go` / `oauth_protector_other.go`（新規）: トークン保存の暗号化境界（Windows は DPAPI ユーザースコープ＋保護 DACL、他 OS は fail-closed）。`desktop/draft_protector_windows.go` と同じ方式（`CryptProtectData`・`CRYPTPROTECT_UI_FORBIDDEN`・`D:P(A;OICI;FA;;;<SID>)`）を root モジュール側に持つ（desktop は別モジュールのため import 不可）。
- `internal/mcp/oauth_test.go`（新規）: `httptest` で AS + RS を立て、ブラウザ起動だけ差し替えて全フローを検証。
- `internal/mcp/http.go`: Bearer 付与、401 時の 1 回リトライ、`resource` の決定。`sseClient` もこのファイル（`newSSEClient` 285 行・`ensure`）に居るため、SSE の 401 も同じヘルパに寄せる。
- `cmd/createcode/mcp.go`: `mcp login <name>` / `mcp logout <name>` / `mcp auth <name>`（状態表示）。
- `docs/archive/createcode-mcp-plugin-compat-plan-2026-10.md`: P2 完了記録。

## 手順

1. **discovery**: `401` の `WWW-Authenticate` を解析し `resource_metadata` を取得。無ければ `/.well-known/oauth-protected-resource`（サーバー URL の path 付き variant も試す）。PRM の `authorization_servers[0]` → `/.well-known/oauth-authorization-server`（404 なら `/.well-known/openid-configuration`）。HTTPS 以外の AS endpoint は拒否（loopback AS はテスト時のみ許可フラグ）。
2. **DCR**: `registration_endpoint` があれば POST `{client_name:"CreateCode", redirect_uris:["http://127.0.0.1:<port>/callback"], token_endpoint_auth_method:"none", grant_types:["authorization_code","refresh_token"], response_types:["code"]}`。`client_id` は issuer 単位で token store に保存し再利用。登録エンドポイントが無い場合は `--client-id` / `CREATECODE_OAUTH_CLIENT_ID` を要求。
3. **authorize**: state（32 byte random）と PKCE verifier を生成。URL に `response_type=code`, `code_challenge`(S256), `code_challenge_method=S256`, `state`, `resource`, `scope`（PRM の `scopes_supported` 先頭）を付与。`127.0.0.1:0` で loopback を listen し、ブラウザを開く。コールバックは `state` 一致と `error` を検査し、5 分でタイムアウト。
4. **token**: `grant_type=authorization_code` + `code_verifier` + `resource` で交換。`expires_in` から `expires_at` を計算。`refresh_token` は rotation され得るので応答の値で上書き保存。
5. **store**: `os.UserConfigDir()/createcode/oauth/<sha256(canonicalRoot)[:16]>/<sha256(resource)[:16]>.json`。中身は DPAPI（`CryptProtectData`、ユーザースコープ、エントロピー固定）で暗号化した JSON `{resource, client_id, token_endpoint, access_token, refresh_token, expires_at, scope}` で、平文はディスクに残さない。ディレクトリとファイルは `D:P(A;OICI;FA;;;<SID>)` の保護 DACL（`desktop/draft_protector_windows.go` と同方式）。書込は temp + rename。非 Windows は fail-closed（`oauth login` が「このプラットフォームでは保存できません」で失敗）。ログ・API 応答・エラーメッセージにトークン値を出さない。
6. **利用**: `httpClient` / `sseClient` は保存済みトークンを読み、期限 60 秒前なら refresh してから `Authorization: Bearer` を付与。401 かつ refresh 可能なら 1 回だけ refresh + 再送（無限ループ禁止）。refresh 失敗時はトークンを削除し `oauth login required: run createcode mcp login <name>` を返す。
7. **CLI**: `mcp login` は上記フローを実行し、成功時に `logged in to <name> (expires ...)`。`mcp auth <name>` は有無と期限のみ表示（トークン値は出さない）。`mcp logout <name>` はファイル削除。
8. **テスト**: `httptest` の AS（metadata / register / authorize / token / refresh）+ RS（401 → 200）を立て、ブラウザ起動関数を差し替えて `login` を実行。PKCE 検証（誤 verifier で拒否）、state 不一致拒否、refresh rotation、期限切れ再送、トークン非表示を assert。

## 非目標（v1 では実装しない）

- 設定 UI からのログイン（v2）。
- macOS Keychain / Linux Secret Service など OS キーチェーン連携（v2）。v1 は Windows DPAPI＋保護 DACL、非 Windows は fail-closed。
- 非 loopback の redirect URI、confidential client（client_secret）、device code flow。
- プロキシ経由の AS 到達性検証。

## Check

- `go vet ./...` EXIT=0
- `go test -race -count=1 ./internal/mcp` EXIT=0（新規 oauth テスト含む。保存ファイルのバイト列に access/refresh token の平文が含まれないことも assert）
- `go test -count=1 ./...` EXIT=0
- `go build ./cmd/createcode` EXIT=0
- 手動: 401 を返すローカル試験サーバー（テスト用 AS を `go run` で常駐させる補助スクリプトは作らない。`oauth_test.go` の e2e で代替）で `createcode mcp auth` が未ログインを表示し、`login` 後に `enabled` な呼び出しが通ること。
- 独立レビュー（read-only）で重大指摘 0。

## リスクと対処

- DCR 非対応 AS: `--client-id` を要求して明示エラー（黙って失敗しない）。
- AS metadata が HTTP のみ: HTTPS 必須として拒否（誤設定の検出）。
- トークン漏洩: DPAPI 暗号化＋保護 DACL でディスク上は平文を置かない。ファイルモードは 0600 も併用。DPAPI は同一ユーザーのみ復号できるため、他ユーザー・他マシンへのコピーでは使えない。
- SSE の長期接続: 再接続時に 401 なら refresh → 1 回だけ再認証。
