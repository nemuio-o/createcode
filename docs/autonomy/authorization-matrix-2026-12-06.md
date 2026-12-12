# G-P0-F 認可マトリクス（再実測、2026-12-06）

対象：ブランチ `r2/operator-cross-access`（master `9d14e19` + 管理者トークンの変更）。
前回：docs/autonomy/authorization-matrix-2026-10-21.md（26 ケース）。今回は 26 ケースを取り直し、R2 の変更のための 7 件を足した。

## 環境

- `scripts/authz-matrix.py <createcode-server.exe> <出力.json>` で再実行できる。
- サーバーは隔離した一時フォルダで起動する（一時の DB・設定・HOME・APPDATA）。本物の `~/.createcode` には触らない。
- AI プロバイダは、ループバックで動く偽のプロバイダ（OpenAI 互換）だけを使う。外部へは送らない。
- 主体：`admin`（サーバーの設定トークン）、`alice`・`bob`（read write）、`reader`（read）、`carol`（read write approve **admin**。API トークンで admin スコープを持つ主体）。トークンの値は記録しない。

## 結果：33/33 PASS

| # | リクエスト | 期待 | 実測 status / Content-Type | detail（先頭） | 判定 |
|---|---|---|---|---|---|
| 1 | GET /health (no auth) | 401 | 401 / application/problem+json | a valid bearer token is required | PASS |
| 2 | GET /health (bad bearer) | 401 | 401 / application/problem+json | a valid bearer token is required | PASS |
| 3 | GET /health (Basic) | 401 | 401 / application/problem+json | a valid bearer token is required | PASS |
| 4 | GET /health?token=<admin> | 401 | 401 / application/problem+json | a valid bearer token is required | PASS |
| 5 | GET /api/v1/sessions (alice) | 200 | 200 / application/json | - | PASS |
| 6 | GET /health (reader) | 200 | 200 / application/json | - | PASS |
| 7 | POST /api/v1/sessions (reader) | 403 scope | 403 / application/problem+json | this token lacks the write scope | PASS |
| 8 | POST /api/v1/queue/run (bob) | 403 admin scope | 403 / application/problem+json | this endpoint requires the admin scope | PASS |
| 9 | GET /health + evil Origin | 403 | 403 / application/problem+json | cross-origin requests are not permitted | PASS |
| 10 | GET /health + localhost Origin (no token) | 403 (loopback Origin needs a bearer header) | 403 / application/problem+json | cross-origin requests are not permitted | PASS（was 401 in 2026-10; stricter since 051de4d (2026-10-22)） |
| 11 | GET /api/v1/sessions/..%2F..%2Fhealth (admin) | 404 | 404 / application/problem+json | no session ../../health | PASS |
| 12 | GET /api/v1/sessions/%2e%2e/health (admin) | 404 | 404 / text/plain | - | PASS |
| 13 | POST /api/v1/sessions temporary (alice) | 201 | 201 / application/json | - | PASS |
| 14 | GET alice temp (alice) | 200 | 200 / application/json | - | PASS |
| 15 | GET alice temp (bob) | 404 | 404 / application/problem+json | no session ses_c2762ae2b9e4f94e | PASS |
| 16 | GET sessions list (bob) | 200, no alice temp | 200 / application/json | - | PASS |
| 17 | GET alice temp changes (bob) | 404 | 404 / application/problem+json | no session ses_c2762ae2b9e4f94e | PASS |
| 18 | POST prompt on alice temp (bob) | 403 | 403 / application/problem+json | the API subject does not own this temporary workspace | PASS |
| 19 | same, cwd omitted (bob) | 403 | 403 / application/problem+json | the API subject does not own this temporary workspace | PASS |
| 20 | same, mode=build (bob) | 403 | 403 / application/problem+json | the API subject does not own this temporary workspace | PASS |
| 21 | POST prompt mode=plan on alice temp (admin = server token) | CHANGED: 2xx accepted, audited | 202 / application/json | - | PASS（was 403 in 2026-10） |
| 22 | GET alice temp (admin = server token) | CHANGED: 200, audited | 200 / application/json | - | PASS（was 404 in 2026-10） |
| 23 | POST prompt mode=build on own temp (bob) | 403 build needs server token | 403 / application/problem+json | build mode requires Authorization: Bearer $CREATECODE_TOKEN | PASS |
| 24 | POST prompt alice, other temp cwd with wrong session | 409 | 409 / application/problem+json | a temporary workspace can only be used by its owning session | PASS |
| 25 | POST prompt without Idempotency-Key (bob) | 400 | 400 / application/problem+json | POST /api/v1/prompt requires an Idempotency-Key header | PASS |
| 26 | GET /health with duplicate Authorization (bob, admin) | 200 (first header) | 200 / application/json | - | PASS |
| 27 | GET alice temp (carol: API token with admin scope) | 404 | 404 / application/problem+json | no session ses_c2762ae2b9e4f94e | PASS |
| 28 | POST prompt on alice temp (carol: admin scope) | 403 | 403 / application/problem+json | the API subject does not own this temporary workspace | PASS |
| 29 | POST prompt on alice temp cwd with wrong session (server token) | 409 | 409 / application/problem+json | a temporary workspace can only be used by its owning session | PASS |
| 30 | GET sessions list (server token) | 200, includes alice temp | 200 / application/json | - | PASS |
| 31 | audit log lines for #21 and #22 | one each, owner=alice | - / - | - | PASS（2 operator lines） |
| 32 | no audit line for carol (#27, #28) | none | - / - | - | PASS |
| 33 | provider calls stayed on the loopback fake | >=1 (from #21), none external | - / - | - | PASS（1 fake calls） |

## 前回からの違い

- **#21・#22（今回の変更）**：サーバーの設定トークンは、他の主体の一時作業場所を持ち主のセッションを通して使える（前回は 403・404）。R0 の決定③（2026-12-05）による。
- **#10（10 月 22 日の変更）**：ループバックの Origin でも、Bearer ヘッダがなければ認証の前に 403 になる（前回は 401）。`051de4d` で、Cookie を使ったクロスサイトの要求を防ぐために厳しくなった。意図どおり。
- **#27〜#33（追加）**：
  - API トークンが admin スコープを持っていても、他の主体の一時作業場所には入れない（#27・#28）。workflows・isolate・parallel を使うために admin スコープを持つ一般の利用者がいるため。
  - サーバーの設定トークンにも「持ち主のセッションからしか使えない」（409）は効く（#29）。
  - 越境は監査ログ（サーバーのログ）に 1 リクエストにつき 1 行残り、拒否されたものは残らない（#31・#32）。
  - プロバイダへの要求はループバックの偽プロバイダだけ（#33）。

## 監査ログの例

    2026/12/06 00:59:15 operator cross-access subject="admin" owner="alice" session="ses_c2762ae2b9e4f94e" method=POST path="/api/v1/prompt" requestId=matrix-21
    2026/12/06 00:59:15 operator cross-access subject="admin" owner="alice" session="ses_c2762ae2b9e4f94e" method=GET path="/api/v1/sessions/ses_c2762ae2b9e4f94e" requestId=matrix-22
