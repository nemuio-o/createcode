# 機能監査 B: GAP-18〜31（ファイル/API/運用）

日付: 2026-10-25 / worktree: `unit/audit-b` / base: `df2a377` / HEAD: `df2a377`

対象は非 UI の到達性（CLI / ツール / serve / 設定）のみ。`desktop/**` と UI 表示は対象外。
ルートは `internal/apiroutes/routes.go` と `cmd/createcode/serve.go`、ツールは
`internal/tool/defaults.go` を基準に確認した。§1.1 の「2026-10-25 完了」主張との差を重点的に見た。

判定内訳: **実装 8 / 部分 3 / 無し 3 / 未確認 0**。

## 1. 判定表

| ID | 判定 | 到達経路 | 根拠 `file:line` | テスト | メモ |
|---|---|---|---|---|---|
| GAP-18 | 実装 | serve: `GET /api/v1/files/tree`、`GET/PUT /api/v1/files/content`、`GET/PUT /api/v1/files` | `internal/apiroutes/routes.go:97-99`、`cmd/createcode/serve.go:564-566`、`cmd/createcode/serve_files.go:112,218,264,317,352-362` | `cmd/createcode/serve_files_test.go:53,137,160,280,334`（実行 ok） | ETag / `base_etag`、409 / 428（content）、413 / 400、2 MiB、同一ディレクトリ tmp→rename。`/api/v1/files` は `/api/v1/fs` の alias で 412。UI ツリーは対象外。 |
| GAP-19 | 部分 | API: `POST /api/v1/attachments`（パス→メタデータ）、`POST /api/v1/attachments/render`（テキスト+画像）、`GET /api/v1/files/tree`（ファイル選択の材料） | `cmd/createcode/serve_lifecycle.go:59,485`、`cmd/createcode/serve.go:547,2727,2759`、`internal/apiroutes/routes.go:80,97-99,168` | `cmd/createcode/serve_lifecycle_test.go:341`、`cmd/createcode/wiring_test.go:123`（実行 ok） | `@` メンションの解決は無い。`@path` はカスタムコマンドの include 展開のみ（`internal/command/command.go:194,214`）。補完・添付 UI は対象外。 |
| GAP-20 | 無し | なし（OS 通知 / トレイ） | `desktop/main.go:20-54`（通知・トレイ初期化なし）、`internal/tool/notify.go:12-18` は Slack webhook、`cmd/createcode/serve.go:2000-2044` はアプリ内通知 | なし | アプリ内 `/api/v1/notifications` と webhook 通知はあるが、OS 通知・トレイではない。UI 面は対象外。 |
| GAP-21 | 部分 | CLI `version`（表示のみ）、serve `GET /api/v1/updates`（CHANGELOG 解析）、`GET /api/v1/releases` | `cmd/createcode/main.go:68-88`、`cmd/createcode/serve.go:3373-3391`、`cmd/createcode/serve_lifecycle.go:430-448` | `cmd/createcode/version_test.go:5`、`cmd/createcode/serve_updates_test.go:18`、`cmd/createcode/serve_lifecycle_test.go:393`（実行 ok） | 更新チェックは HEAD に無い。`internal/update` も `GET /api/v1/update` も無い。`version --check` はフラグを無視して `createcode dev` を出し exit 0（実測）。`unit/update` の `8a5eab9` に未マージ実装がある。 |
| GAP-22 | 実装 | CLI `createcode init [--cwd/--provider/--api-key-env/--model/--yes/--force/--verify/--json]`、`onboard` | `cmd/createcode/main.go:205-214`、`cmd/createcode/init.go:69,322,581` | `cmd/createcode/init_test.go:31,104,176,202,229`、`cmd/createcode/onboard_test.go:46`（実行 ok） | UI 導線は対象外。`--verify` は実ネットワーク（未確認）。 |
| GAP-23 | 実装 | CLI `doctor --json`、serve `GET /api/v1/doctor`、`GET /api/v1/diagnostics?format=text` | `cmd/createcode/main.go:3358,3383-3393`、`cmd/createcode/serve_lifecycle.go:47-48,1004`、`cmd/createcode/serve_diagnostics.go:14`、`internal/apiroutes/routes.go:153-154` | `cmd/createcode/doctor_test.go:10`、`cmd/createcode/serve_diagnostics_test.go:14,85,113`、`internal/diagnostics/diagnostics_test.go:26,42`（実行 ok） | UI の診断/サポート画面は対象外。秘密は個数/マスクのみ。 |
| GAP-24 | 実装 | CLI `keymap list/set/reset/validate`、serve `GET/PUT /api/v1/keymap`、`GET /api/v1/commands` の `catalog` | `cmd/createcode/main.go:220-224`、`cmd/createcode/keymap.go:13`、`cmd/createcode/serve.go:540-541,2330`、`cmd/createcode/serve_keymap.go:14`、`internal/apiroutes/routes.go:71-72` | `cmd/createcode/keymap_test.go:13`、`cmd/createcode/serve_keymap_test.go:18,128,170`、`internal/keymap/keymap_test.go:19-341`（実行 ok） | UI のキーキャプチャ/競合表示は対象外。 |
| GAP-25 | 実装 | CLI `--lang`（run/chat/doctor/serve）、環境変数 `CREATECODE_LANG` / `LC_ALL` / `LANG`、serve の problem title 翻訳 | `cmd/createcode/main.go:450-462,541-548,3373-3380`、`cmd/createcode/serve.go:1178-1182,1251-1258`、`internal/i18n/i18n.go:42-63` | `cmd/createcode/i18n_test.go:10-98`、`internal/i18n/i18n_test.go:14-87`（実行 ok） | 全文字列の移行ではない（usage のコマンド一覧等は英語のまま）。UI なし。 |
| GAP-26 | 無し | なし（`app-server` サブコマンド無し） | HEAD に `internal/acp` 無し（`git ls-tree -r --name-only HEAD` で 0 件）、`cmd/createcode/main.go` に `app-server` の分岐無し | なし（`createcode app-server` は `unknown command` exit 1） | `unit/acp` の `5887d4e` に未マージ実装（`internal/acp/server.go`、`cmd/createcode/app_server.go`）。§1.1 は完了と主張。 |
| GAP-27 | 実装 | serve 全ルートの OpenAPI 3.1 spec（`docs/openapi.json`） | `internal/apiroutes/routes.go:20-181`、`docs/openapi.json`、`cmd/openapi-gen/main.go` | `cmd/createcode/serve_openapi_test.go:109`（`TestOpenAPISync`）、`:191`（`TestRouteTableMatchesRegistration`）、`cmd/createcode/serve_openapi_schema_test.go:22`（実行 ok） | 現在 160 paths / 200 operations。GAP 単位文書の 154 / 192 は生成時点が古い。 |
| GAP-28 | 部分 | run と serve の prompt 実行は native Anthropic/Gemini。chat、scheduled、parallel、opinion、init verify、models refresh は OpenAI 互換 | `internal/provider/factory.go:14-27`、`internal/provider/anthropic.go:21,27`、`internal/provider/gemini.go:18,24`、`cmd/createcode/main.go:869`、`cmd/createcode/serve.go:4980`。非配線: `main.go:2942,3304,4982`、`opinion.go:86`、`init.go:158`、`serve.go:3201`、`serve_lifecycle.go:188` | `internal/provider/factory_test.go:5,26,52`、`anthropic_test.go`、`gemini_test.go`（httptest、実行 ok） | 鍵保存は `secrets.json` + Windows ACL で、DPAPI ではない（`internal/config/secrets.go:117,136-150`）。実 API・実鍵は未確認。 |
| GAP-29 | 実装 | CLI run/chat の `--image`、serve `POST /api/v1/attachments/render` の `images`、provider の `ContentPart` | `cmd/createcode/main.go:668-682,787,869,2998`、`cmd/createcode/serve.go:547,2727,2759`、`internal/provider/content.go:148,175` | `cmd/createcode/wiring_test.go:35,77,123,233`、`internal/attach/images_test.go:27`（実行 ok） | 最初のターンのみ。セッション DB には画像を保存しない。実 vision モデルは未確認。 |
| GAP-30 | 実装 | tool `background_jobs`（`start/list/get/logs/stop`） | `internal/tool/defaults.go:40`、`internal/tool/background_jobs.go:31,56-82`、`internal/bgjob/bgjob.go` | `internal/tool/background_jobs_test.go:118,181,210,224,240,249,261`、`internal/bgjob/bgjob_test.go:70,113,146,167`（実行 ok） | HTTP API と UI は無い。read-only（plan）レジストリには未登録。Windows で検証。 |
| GAP-31 | 無し | なし（`notebook` ツール無し） | HEAD に `internal/notebook` 無し、`internal/tool/defaults.go` に `NotebookTool` 無し。`createcode tools list --json` にも `notebook` は出ない | なし | `unit/notebook` の `09733cc` に未マージ実装（`internal/notebook`、`internal/tool/notebook.go`）。§1.1 は完了と主張。 |

## 2. 報告と実装が違うもの

1. **GAP-21 / GAP-26 / GAP-31 は HEAD で到達不能**。§1.1 は「完了」とし、`gap-21-update-check-2026-10-24.md`、
   `gap-26-acp-2026-10-24.md`、`gap-31-notebook-2026-10-24.md` を証跡に挙げるが、これら 3 文書は HEAD に存在しない。
   実装は `unit/update`（`8a5eab9`）、`unit/acp`（`5887d4e`）、`unit/notebook`（`09733cc`）にあり、master 系へ未マージ。
   `internal/update`、`internal/acp`、`internal/notebook` は HEAD のツリーに無い。
2. **GAP-28 は「native 2 種 実装済」だが配線は部分**。`provider.ForModel` は run（`main.go:869`）と serve の
   prompt core（`serve.go:4980`）だけで使われ、chat・scheduled・parallel・opinion・init verify・models refresh は
   `provider.New` のまま。Claude/Gemini のモデル名を chat で選んでも native 経路に入らない。
   また「鍵保存」は DPAPI ではなく、`secrets.json` と ACL のみ。
3. **GAP-21 の `version --check` は黙って無視される**。`versionOutput` は `--json` 以外を検証しないため、
   `createcode version --check` が更新確認をしたように見えて `createcode dev` を出し exit 0 になる。
   未実装フラグは fail-closed にすべき。
4. **GAP-23 は報告（doctor のみ）より進んでいる**。`GET /api/v1/diagnostics` と `doctor --json` が HEAD で動く。
   一方で UI の診断/サポート画面は対象外のまま。
5. **GAP-27 は同期しているが証跡の件数が古い**。`TestOpenAPISync` は通るが、現在の生成物は 160 paths / 200 operations。
   単位文書の 152〜154 paths / 188〜192 operations は時点差であり、機能差ではない。

## 3. 未確認の理由

- GAP-22 `--verify` と GAP-28 の Anthropic/Gemini 実 API、GAP-29 の実 vision モデルは、外部ネットワークと実鍵が必要。
  リポジトリのテストは `httptest` / フェイク provider のみで、実サービス到達は確認していない。
- GAP-30 の非 Windows（Linux/macOS）のプロセスツリー停止と所有権トークンは、この環境（Windows）では実行していない。
  Linux 向けビルドの検証はあるが、挙動テストは未実行。
- GAP-19 の `@` メンション補完・添付 UI と GAP-20 の OS 通知・トレイは UI/OS 統合が必須で、本監査の対象外。
  非 UI 側には、添付 API とアプリ内通知 API だけがある。
- GAP-21 のリモートマニフェスト取得は、HEAD に実装が無いため確認不能。`unit/update` 側のテストも `httptest` のみ。
- GAP-26 / GAP-31 は HEAD にコードが無いため、未マージブランチのテストを本監査の到達性証跡には数えていない。

## 4. 次に直すべき上位 3 件

1. **§1.1 と HEAD を一致させる**。`unit/update`、`unit/acp`、`unit/notebook` を master 系へ統合して
   ルート・CLI・ツール登録・テストを HEAD で通すか、§1.1 の GAP-21/26/31 を「未統合」に戻す。
   併せて、§1.1 が参照する `docs/autonomy/units/*.md` の存在を CI で検査する。
2. **GAP-28 の配線と鍵保護を完成させる**。chat / scheduled / parallel / opinion / init verify / models refresh を
   `provider.ForModel` に寄せ、Claude/Gemini の integration test を追加する。鍵は DPAPI（Windows）または
   OS keychain に移すか、§1.1 の「鍵保存」表現を修正する。
3. **`version --check` を fail-closed にする**。GAP-21 を統合するまでの間は未知フラグとして exit 1 にし、
   更新確認を実装する場合は `GET /api/v1/update`、`CREATECODE_UPDATE_URL`、キャッシュ TTL を含む
   `unit/update` の契約を HEAD に載せる。

## 5. 実行した検証

- `go test ./cmd/createcode -run 'TestFiles|TestWriteWorkspaceFileFailureKeepsOriginal|TestOpenAPI|TestRouteTable|TestInit|TestOnboard|TestDiagnostics|TestDoctor|TestKeymap|TestCommandsEndpointIncludesCatalog|TestRunLang|TestProblemTitle|TestResolveLangFlag|TestRunImage|TestAttachmentsRenderImageParts|TestChatImage|TestVersionOutput|TestUpdatesEndpoint|TestAttachmentsEndpoint' -count=1 -timeout=600s`
  → `ok github.com/nemuio-o/createcode/cmd/createcode 20.560s`
- `go test ./internal/diagnostics ./internal/keymap ./internal/i18n ./internal/provider ./internal/tool ./internal/bgjob -run 'TestDefaultProbesCoverExpectedIDs|TestCollectReportShapeAndSecretMasking|TestForModel|TestNormalizeKey|TestNormalizeWhen|TestValidate|TestResolvePrecedence|TestCatalogUnique|TestResolveOrder|TestNormalize|TestUnknownKeyReturnsKey|TestPlaceholders|TestCatalogKeyParity|TestBackgroundJobsLifecycle|TestBackgroundJobsRegistered|TestStartRecords|TestStopKillsProcessTree|TestConcurrentLimit' -count=1 -timeout=600s`
  → 全 6 パッケージ `ok`（2.558s / 1.309s / 1.224s / 2.990s / 4.784s / 2.975s）
- `go run ./cmd/createcode version --check` → `createcode dev`、exit 0（`--check` が無視されることを確認）
- `go run ./cmd/createcode app-server` → `unknown command: app-server`、exit 1
- `go run ./cmd/createcode tools list --json` → `background_jobs` あり、`notebook` なし
- `go run ./cmd/createcode keymap list --json` → `version: 1` と既定 bindings を返す
- `git ls-tree -r --name-only HEAD` → `internal/acp`、`internal/notebook`、`internal/update`、`cmd/createcode/serve_update_check.go`、`cmd/createcode/app_server.go` は 0 件
- `git for-each-ref refs/heads/unit/acp refs/heads/unit/notebook refs/heads/unit/update` → `5887d4e` / `09733cc` / `8a5eab9`
