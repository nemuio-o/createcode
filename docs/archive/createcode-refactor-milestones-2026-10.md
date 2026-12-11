# CreateCode — 修正後マイルストーン（M0〜M9, v3.1）

全 M 共通の合格条件:
- `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 緑。
- CLI の引数・出力は維持。
- SQLite データを無断で破壊しない（dev リセットは明示同意時のみ・事前バックアップ）。
- 1 M = 1〜数 commit。UI 項目は ChatGPT の UI 理想像議論が終わるまで保留（触らない）。

## 確定方針（v3）
- 未公開プロジェクトのため旧 API 互換は**要件にしない**。単一契約（版スキームは単一）。
- Desktop UI を主操作環境、Mobile UI は将来。TUI は実装対象外。
- Desktop/Mobile は**同一 API・同一バックエンド・同一状態モデル**を使う。CLI UX は維持（内部は共通サービス層へ統一）。

## 横断仕様（全 EP に適用）
- base `/api/v1`。`Deprecation`/`Sunset`。
- エラー `application/problem+json`（RFC 9457: type/title/status/detail/instance + code）+ `X-Request-Id`。
- 一覧 `{items[], nextCursor}`（不透明 cursor、並び順固定）。
- 更新系は `If-Match`(ETag) 必須。欠落=**428**、不一致=**412**、状態競合=409。**サーバは単一の strong validator（表現全体の内容ハッシュ。tokens/updated_at も含む）を ETag として返し、If-Match は同じ値で strong 比較する**（weak validator や編集フィールド限定ハッシュは使わない。RFC 9110 §8.8.1/§13.1.1）。
- 冪等: `Idempotency-Key`（IETF draft, RFC でない）。scope=EP×token subject×key、TTL 24h、SQLite 永続。**完了再送=元応答再生 / 同一キー異内容=422 / 実行中(concurrent)=409**。変更系 POST のみ。ヘッダ値は引用符付き String（RFC 8941）を受理。**冪等記録(24h)と run 行(永続)は別ライフサイクル**（24h 後の再送は新規 run）。
- LRO: Operation=run。受付時に run 行を**単一 tx の新メソッド `AdmitRun`**（run.status=pending + idempotency 行を同時 INSERT、`BeginTx` 非ネスト。tx 保持中に `s.db` を直接使う補助クエリを呼ばない）で作成 → `202 + Location: /api/v1/runs/{id}`。**lease/running は実行開始時**。`GET /runs/{id}` = `{name, done, metadata, response?|error?}`（done=true で一方のみ; status→result 写像: completed→response / failed|cancelled|interrupted_unknown→error / pending|running→done=false）。run に `response`,`session_id` 列。
- runID 採用（二重 run 防止）: `AdmitRun` が採番した runID を agent に渡す。`agent.Run` は **runID が空のときのみ**自身で `Begin` する（CLI 直呼び互換）。HTTP/serve 経路は渡された runID を採用し、executor が pending→running＋lease を担う。`Ledger` に `Adopt(runID)`/`Start` を追加し、二重 run 行を作らない。
- run.status 語彙: `pending|running|completed|failed|cancelled|interrupted_unknown`。**pending は作成時刻 TTL で回収**（`Reconcile` に `status='pending' AND time_created < now-pendingTTL` を追加。即時回収は禁止）。admission は pending/全体上限超過で **503(no-cache)+Retry-After**、他は 202。
- 停止: `Ledger` interface に `StopRequested` 追加、runner が ≤1s poll、`RequestStop` は running 限定、`/cancel`=live cancel + RequestStop。
- 認証: 正 `CREATECODE_SERVE_TOKEN`、`CREATECODE_TOKEN` は別名。初回 bootstrap admin を `api_tokens` へ seed。**全 EP fail-closed（loopback でも token 必須・例外なし。`health`/`ready` も対象）**、欠落=401+`WWW-Authenticate`、scope不足=403+`insufficient_scope`。監査 actor=token subject（`tool_intent.actor` 追加）。レート: 主体別=429(任意)、全体=503。**`serve_test.go` は token を注入するよう更新**（M2 の対象に明記）。
- 認可 scope: `read|write|approve|admin`。
- 承認: CLI 対話=`CLI approver`（不変、`--yes` のみ Auto）。**非対話（serve/schedule/subagent/parallel）= deny-unless-allowed + 非同期承認**。`POST /approvals/{id}/allow-always` は `approvals` に記録＋`.createcode/permissions` の allow/allow_cmd へ書戻し（**書戻し用の permissions ライタ（既存行マージ・コメント保持・atomic replace）を新設**）。優先: tool deny > path deny > allow > allow-always > base。
- SSE: 型=`token|tool|state|approval|log|notice|error`。DBバックのイベント表（AUTOINCREMENT で単調 id）、`Last-Event-ID` 差分配信、窓外=`resync`、溢れ=`gap`、`:keepalive`。配信は**全行読み切り→Close→書込**（単一接続の head-of-line 回避）。イベント書込は状態変更と同一 tx。Desktop=fetch-stream(ヘッダ認証)、`/ui`=cookie。
- effort: `low|medium|high`。`Chat`/`ChatStream` の opts{Effort}。catalog に能力フラグ（静的真偽,未検証注記）。非対応=**省略(fail-open)**、fallback は effort 継承。
- ストリーミング: `ChatStream(ctx,model,msgs,opts)` を**別 interface** で新設（`Completer` は不変 or オプション引数）。usage は `include_usage` で取得し budget へ反映。
- trash: `settings.retention.enabled=false` 既定 ＋ `trash_days=30`（有効時のみ）。ADR(`t44:45`,`t6c:19`,`plan:25`)を「既定は無期限、有効時のみ自動パージ」へ更新。
- `--addr` 非 loopback は token 必須(fail-closed)＋Origin 検査。`VerifySQLite` は `file:...?mode=ro` で read-only 化（**M1b の WAL 判断より前に実施**。M9 の記述は重複なので削除）。
- 冪等キー: 変更系 POST は `Idempotency-Key` 必須（欠落=400）。**action-POST（`/cancel`・`/approvals/*` 等）は `If-Match` を要求しない**（`If-Match` は資源更新 PUT/PATCH のみ）。
- `Reconcile` の pending TTL 回収も `kind='job'` を対象外にする（queued job を誤中断しない）。
- `Completer` は不変とし `ChatStream` は**別 interface**（確定）。M2 の依存に M1c を含める。

## DB 計画（v3）
- 中央 migration manager（`schema_migrations`）。既存 DB は**テーブル有無で baseline seed**。`ALTER` 黙殺を廃止し成否を記録。各 `New` は manager を呼ぶ形へ。**auto 適用と manual(`--apply`) 専用 step を区別**（DROP 等の破壊 step は auto では流さない）。
- 新規テーブル: `events`(id, session, type, payload, ts) / `approvals`(id, run_id, session, tool, args, status, expires_at, decided_by, decided_at) / `api_tokens`(subject, scopes, secret_hash, created_at, revoked_at) / `idempotency`(scope, key, req_hash, run_id, status, response, created_at, expires_at) / `notifications` / `errors`。
- `run` 列追加: `prompt/mode/cwd/error/kind/response/session_id`（M1b）。`tool_intent.actor` 追加。
- `messages`: `AppendMessages` を tx 内 `MAX(seq)+1` へ。`UNIQUE(session_id,seq)` は**一意インデックス**で、`ROW_NUMBER() ... ORDER BY id` backfill の**後**に作成（既存 `messages_session_seq` 索引を整理）。空 session の `seq` は 0 起点。
- job→run 移行は**2段階・非破壊**: M1b=列追加＋`INSERT..SELECT` backfill（version ガード＋`WHERE NOT EXISTS`/`INSERT OR IGNORE` で冪等）＋dual-write（`EnqueueJob`/`claimJob`/`FinishJob`/`FailStaleRunningJobs` を**1 tx で job+run 両書込**、`job` 残す）。M1c=`createcode migrate --apply`（**backup 必須・検証成功時のみ**）で DROP。**自動 DROP しない**。
- 移行中は run 読取に `kind` フィルタを必須化（`status`/`logs`/`audit`/`/runs`/`/status`/`AdminSummary`/**`Reconcile`/`ListUnknown`/`FailStaleRunningJobs`/`/events`**）。**job 由来 run（kind='job'）には `process_lease` を付けず、`Reconcile` の lease 失効中断化の対象外にする**（実行中 job を誤って `interrupted_unknown` 化しない）。status 語彙写像: job `queued`→run `pending`、job `done`→run `completed`。
- WAL は M1b で判断（`VACUUM INTO` backup 整合確認後）。

## マイルストーン

| M | 目的 | 対象（主） | 依存 | 主な回帰リスク | テスト／合格条件 | ロールバック |
|---|---|---|---|---|---|---|
| M0 | `internal/core` 足場。run を委譲（挙動不変） | 新 `internal/core`、`serve.go:555-643`、`main.go:598-639` | — | job/ledger 記録順 | `/prompt`・`run` 出力等価、core 単体テスト | commit revert |
| M1 | agent 実行パイプライン6重複を `core.Run` に一本化 | `main.go:598-639,2212-2248,2291-2301,2502-2530,3999-4022` | M0 | 承認モード/budget/retries 差 | `cmd`/`agent` 全緑＋run/chat/run-due/parallel スモーク | commit revert |
| M1b | DB 基盤（前置）: migration manager + run 列 + backfill + dual-write + seq/UNIQUE + kind 対応 | `internal/session/store.go`, `internal/run/run.go`, 新 `migrations` | M1 | 既存DB前方移行、重複seq、kind 混入、Reconcile 誤中断 | migration 冪等、既存DB移行後 全緑、dual-write 1tx、Reconcile job 非対象 | **前進のみ**（backfill は戻せない）: rollback は backup 復元。M1b 適用後は旧バイナリを使わない（kind 非対応で二重表示） |
| M1c | 読取/claim の run 化完了後、`migrate --apply` で `job` DROP | run reader/claim 全差替え、`migrate apply` | M1b | 差替え漏れで CLI/serve 破損 | `queue/status/logs`・serve・テスト全緑 | backup 復元（前進のみ） |
| M2 | API 基盤（横断）。`/api/v1` 置換・全認証・problem+json・X-Request-Id・ページング・冪等・LRO・版管理 | `serve.go`(handler 置換, 旧EP削除。**`/api/v1/events` は状態のみの仮実装として M2 で用意し、削除窓を作らない**)、`internal/config`、`internal/run`、**`serve_test.go`(token注入)** | M1,M1b | 全EP 401、旧EP即消(利用者ゼロ) | 全 `/api` 無トークン401、problem+json、202+Location、冪等(422/409)、ETag 428/412、serve_test 緑 | commit revert |
| M2b | provider effort + `ChatStream` | `internal/provider/openai.go`、`internal/agent`、`internal/model/catalog.go` | M2 | `Completer` 波及、usage 取得 | effort omit/継承、stream usage 反映 | commit revert |
| M3 | イベント基盤（EventBus＋/events: id/replay/resync/多重化/DBバック。M2 の仮実装を拡張） | 新 `internal/core`, `serve.go`, `events` 表 | M2 | 順序/replay/単一接続 | 順序配送、再接続で欠損なし、gap/resync | `/events` を M2 の状態のみ実装へ戻す |
| M4 | 承認の非同期化・永続化（`Auto` を非対話で廃止） | `internal/approval`(AsyncApprover, permissions ライタ), `internal/session`(approvals), `serve.go`, `main.go`(非対話4経路) | M2 | build 運用が承認API へ（意図） | 期限切れ/二重承認拒否、単一コンシューマ、allow-always | Auto フラグで戻す |
| M5 | ワークスペース（fs/git/terminal/changes/diff/comments/verify/checkpoints） | 新 `core/workspace`, `tool/{fs,replace,move,copy,verify}.go`, `gitops.go`, `checkpoint`, `session/comments.go` | M2/M3 | 書込競合(If-Match→412)、選択的stage vs `add -A` | 412、stage/unstage 粒度、端末 SSE | ルート削除 |
| M6 | 構成（agents/projects/skills/rules/memory/hooks/mcp/plugins/settings/profiles/tools/models） | `internal/{agentdef,session,skill,rules,memory,hooks,mcp,plugin,config,model}`, `tool/tool.go` | M2 | secret 露出(伏字) | CRUD 往復、設定反映、tool registry | ルート削除 |
| M7 | 実行・監視（runs詳細/cancel/queue/logs/audit/notifications/errors/schedules/triggers/recovery/trash/purge） | `internal/run`(RunDetail/AdminSummary/RequestStop 配線), `schedule`, `trigger` | M2/M3/M4 | クロスプロセス cancel | CRUD、cancel 伝播、reconcile | ルート削除 |
| M8 | ライフサイクル・統合（export/import/backup+restore/storage/usage/setup/doctor/support/recovery/update/github/parallel/opinion/devserver/preview/voice/attachments/browser/extensions/isolate/workflow run/templates） | `internal/{github,parallel,taskgraph,worktree,opinion,model,devserver,browser,voice,attach,release,session/export}` | M2–M7 | 破壊操作(purge)、SSRF | export/import 往復、backup 復元、各 read 認証 | ルート削除 |
| M9 | 硬化・文書（`ui-contract.md`/本 doc 更新、CORS/Origin、レート、`VerifySQLite` ro 仕上げ、監査 actor 仕上げ、`/ui` 配線） | `docs/*`, `serve.go`, `internal/session/export.go` | M2–M8 | 低 | 文書整合、CORS/Origin テスト | commit revert |

## EP ドメイン（代表）と M 割当
- M2: health/ready, sessions(基本), runs, events(仮), auth。
- M3: events(id/replay)。
- M4: approvals。
- M5: fs, git, comments, terminal, sessions/{verify,checkpoints,changes,revert}。
- M6: agents, projects, skills, rules, memory, hooks, mcp, plugins, settings, models, tools。
- M7: runs詳細/cancel, queue, logs, audit, notifications, errors, schedules, triggers, recovery, trash, purge。
- M8: storage, usage, setup, doctor, support-bundle, backup(+restore), export/import, releases/updates, search, github, worktrees, parallel, opinion, devserver, preview, screenshot, voice, attachments, extensions, isolate, workflows, templates。

## 停止・通知
- 停止条件: 全 M 完了 / 締切 2026-10-14 10:00 JST / `gofmt/build/vet/test` が同一箇所で2回失敗 / データ破壊・設計ブロッカー。
- 停止時: `memory/handoff-<session8>.md` を書き、`.oc-remote-chains.json` を削除し、オーケストレーター `ses_ecf673fdcffe2hU97TICpC1EvZ` に通知。
