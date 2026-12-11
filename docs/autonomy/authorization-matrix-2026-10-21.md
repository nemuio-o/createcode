# G-P0-F 認可マトリクス（二主体 HTTP 実測）

実行日: 2026-10-21（JST）
対象: 隔離 API `http://127.0.0.1:8090`（`go run ./cmd/createcode serve`、`CREATECODE_DB=C:\Users\dev\AppData\Local\Temp\opencode\cc-ui-audit\ui.db`）
クライアント: Python 3 `http.client`（環境プロキシの影響を避けるため）
関連: `docs/archive/createcode-release-readiness-plan-2026-10.md` G-P0-F、`docs/autonomy/SURFACE_AUDIT.md:65-75`

## 主体

- `admin`: サーバ設定トークン（`CREATECODE_TOKEN`、subject `admin`、scopes `read write approve admin`）。値は記録しない。
- `alice`: `api_tokens` に直接投入した使い捨てトークン（subject `alice`、scopes `read write`）。
- `bob`: 同上（subject `bob`、scopes `read write`）。
- `reader`: 同上（subject `reader`、scopes `read`）。

トークン発行 HTTP エンドポイントは存在しないため、`api_tokens`（`subject, scopes, secret_hash, created_at, revoked_at`）へ SHA-256 hex を直接投入した。値は本ドキュメントおよびリポジトリに記録しない（隔離 DB の使い捨て）。

## 結果

| # | リクエスト | 期待 | 実測 status / Content-Type | detail（先頭） | 判定 |
|---|---|---|---|---|---|
| 1 | `GET /health`（認証なし） | 401 | 401 / `application/problem+json`、`WWW-Authenticate: Bearer realm="createcode"` | a valid bearer token is required | PASS |
| 2 | `GET /health`（不正 Bearer） | 401 | 401 / problem+json、同上 | 同上（トークン有無を区別しない） | PASS |
| 3 | `GET /health`（`Authorization: Basic ...`） | 401 | 401 / problem+json、同上 | 同上 | PASS |
| 4 | `GET /health?token=<admin>`（クエリ指定） | 401 | 401 / problem+json | 同上 | PASS |
| 5 | `GET /api/v1/sessions?limit=5`（alice） | 200 | 200 / `application/json` | - | PASS |
| 6 | `GET /health`（reader） | 200 | 200 / `application/json` | - | PASS |
| 7 | `POST /api/v1/sessions`（reader） | 403 scope | 403 / problem+json、`code=insufficient_scope` | this token lacks the write scope | PASS |
| 8 | `POST /api/v1/queue/run`（bob） | 403 admin | 403 / problem+json、`code=insufficient_scope` | this endpoint requires the admin scope | PASS |
| 9 | `GET /health` + `Origin: https://evil.example` | 403 | 403 / problem+json | cross-origin requests are not permitted | PASS |
| 10 | `GET /health` + `Origin: http://localhost:5173` | Origin 許可 → 401 | 401 / problem+json | a valid bearer token is required | PASS |
| 11 | `GET /api/v1/sessions/..%2F..%2Fhealth`（admin） | 404・逸脱しない | 404 / problem+json | no session ../../health | PASS |
| 12 | `GET /api/v1/sessions/%2e%2e/health`（admin） | 404・逸脱しない | 404 / `text/plain; charset=utf-8` | 404 page not found | PASS（形状は観察事項） |
| 13 | `POST /api/v1/sessions`（alice, temporary） | 201 | 201 / `application/json`（id, cwd, workspaceType=temporary） | - | PASS |
| 14 | `GET /api/v1/sessions/{alice_temp}`（alice） | 200 | 200 / `application/json` | - | PASS |
| 15 | `GET /api/v1/sessions/{alice_temp}`（bob） | 404（存在秘匿） | 404 / problem+json | no session … | PASS |
| 16 | `GET /api/v1/sessions?limit=200`（bob） | alice の temp を含まない | 200 / `application/json`、alice の temp なし | - | PASS |
| 17 | `GET /api/v1/sessions/{alice_temp}/changes`（bob） | 404 | 404 / problem+json | no session … | PASS |
| 18 | `POST /api/v1/prompt`（bob, alice の sessionID/cwd, mode 省略） | 403 workspace | 403 / problem+json | the API subject does not own this temporary workspace | PASS |
| 19 | 同上（bob, cwd 省略） | 403 workspace | 403 / problem+json | 同上（サーバ側で cwd 補完後も拒否） | PASS |
| 20 | 同上（bob, `mode=build`） | 403（workspace か build） | 403 / problem+json | 同上（workspace 境界が先に拒否） | PASS |
| 21 | 同上（admin, `mode=plan`） | 403 workspace | 403 / problem+json | the API subject does not own this temporary workspace | PASS（後述の観察事項） |
| 22 | `GET /api/v1/sessions/{alice_temp}`（admin） | 404 | 404 / problem+json | no session … | PASS（後述の観察事項） |
| 23 | `POST /api/v1/sessions`（bob, temporary）→ `POST /api/v1/prompt`（bob, 自 temp, `mode=build`） | 403 build mode（設定 token 以外） | 403 / problem+json、title `Forbidden` | build mode requires Authorization: Bearer $CREATECODE_TOKEN | PASS |
| 24 | `POST /api/v1/prompt`（alice, 自分の別 temp の cwd を sessionID 違いで指定） | 409 mismatch | 409 / problem+json | a temporary workspace can only be used by its owning session | PASS |
| 25 | `POST /api/v1/prompt`（bob, alice の temp, `Idempotency-Key` なし） | 400 | 400 / problem+json | POST /api/v1/prompt requires an Idempotency-Key header | PASS |
| 26 | `GET /health`（`Authorization` ヘッダ重複: bob → admin） | 200（先頭ヘッダ採用） | 200 / `application/json` | - | PASS（観察事項） |

## 境界として確認できたこと

- 認証は全 API で Bearer 必須。`/ui` と `/api/v1/ui/login` のみ公開。401 はトークンの存在有無・形式（Basic/クエリ）を区別しない。
- Origin は `Origin` が付く場合のみ検証され、host 不一致かつ loopback 以外は 403。許可済み Origin でも認証は別途必要。
- temp workspace は subject に束縛される。他主体の session は 404 で秘匿され、一覧にも出ず、prompt は 403。sessionID と cwd の組み合わせ逸脱は 409。
- workspace 認可は `idempotency` ミドルウェア内（`serve.go:633` → `workspace_authorization.go:17`）でも実行されるため、他主体 temp への prompt はハンドラの build mode 判定より先に 403 になる。build mode の設定トークン必須判定（`serve.go:1257`）は、workspace 認可を通った後に効く（#23）。
- パス逸脱（`%2F`、`%2e%2e`）は Go mux とセッション lookup で 404 になり、workspace 外へは到達しない。

## 観察事項（今回のゲートでは修正しない）

1. admin（設定トークン）は他主体の temp workspace を読めない（#21, #22）。単一ユーザーデスクトップとしては厳格な分離で安全側だが、「admin は全 workspace を運用できるべきか」は製品判断が必要。決める場合は別計画書で扱う。
2. `%2e%2e` のような mux 正規化段階の 404 は `text/plain` で返る（#12）。RFC 9457 形状の統一は ERR-API-01 の範囲。
3. `Authorization` ヘッダ重複時は先頭を採用する（#26）。Go 標準の `Header.Get` の挙動で、不正バイパスではないが、重複を 400 にする hardening 余地がある。
4. `/api/v1/screenshot` の外部 URL は admin かつ `CREATECODE_SCREENSHOT_CMD` 設定時のみ実行（未設定の隔離環境では 501）。news 取得の URL 検証は既存ユニットテスト（localhost・credentials 拒否）で担保されており、本マトリクスでは実 fetch を発生させていない。
5. 本マトリクスは隔離 API の実測であり、Windows Wails/WebView の製品受け入れ（G-P0-A/B 等）とは別証拠。

## 再実行方法

`C:\Users\dev\AppData\Local\Temp\opencode\cc-ui-audit\authz_matrix.py` と `authz_matrix2.py`（隔離環境の使い捨て）。出力は同ディレクトリの `authz-matrix.json` / `authz-matrix-2.json`。トークンは `token.txt` と上記使い捨て値のみを使用し、リポジトリには保存しない。
