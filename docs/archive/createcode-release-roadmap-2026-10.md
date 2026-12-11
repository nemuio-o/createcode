# CreateCode 利用可能化ロードマップ（2026-11-04 更新）

ゴール: 一般公開（ダウンロード→起動→日常利用できる状態）。デザイン詳細は `createcode-design-roadmap-2026-10.md`。
対象: CreateCode。公開より先に、Windows上で日常利用できる状態にする工程を定義する。一般公開は利用可能化の後に判断する。
前提（2026-10-15 確認）: `go build ./...` 正常。`internal/` 35 パッケージが存在。テスト全緑は未確認。旧SSR（`ui/` 26ファイル、`/ui`、`/api/v1/ui/login`）は2026-10-31に削除。

更新日: 2026-11-04
本書は現状確認と推奨計画であり、未決の製品範囲を承認済みとして扱わない。
## 現状把握と計画（2026-11-04）

以下は当日リポジトリ、Notionの最新記録、GitHub、Codex内ブラウザーを突き合わせたスナップショット。UIで確認できない事項をコードテストのPASSで代用しない。

| 領域 | 確認済みの状態 | 判定 |
|---|---|---|
| 統合基点 | PR #81は `78b3cc4` として `master` へマージ済み。修正後の同一HEADでGitHub Actions 4/4成功。`TestDoctorHumanOutputUnchanged` のTempDir cleanup競合をGo telemetry無効化で避けた。これはRace警告の確認ではなく、テストの一時ディレクトリ競合への対処。 | 旧PRの統合は完了。以降は新たに見つかった問題を小さく修正し、対象CIを通してから統合する。 |
| 機能台帳 | `createcode-trace-136.csv` はbackend Statusが134 implemented / 1 partial / 1 blocked-by-ui-scope。現worktreeの最新列別評価はDesktop 38/136（15 partial）、API 38/136（11 partial、ID35 N/A）、Behavior 42/136（29 partial）。GoalPlan browser harnessはtest runner stubを使用しproduction async loopを通していない。 | ID21の実ツール上限とACPを含むbudget配線を修正した。Settingsには読み取り表示のみ。ID22の自動サイズ戦略を全Agent入口に適用したが、分類品質とWindows受け入れは未検証。ID23/24で子Runをledgerへつなぎ、ID27で親Run詳細から子Runの依頼・状態・結果を確認可能にした。子Run単位の復旧/制御と利用量の親集計、build Agentの承認境界は未完了。部分・環境依存を明示し、backend Statusは受け入れ証拠なしに変更しない。 |
| API操作 | The 2026-11-02 operation map had 209 rows, but a direct OpenAPI diff found 10 existing operationIds missing from the map. The current worktree has 221 OpenAPI operations and 221 map rows; committed HEAD/origin/master has 219. The two extra working-tree operations are `POST /api/v1/fs/operations` and `POST /api/v1/runs/{id}/resume`. Recorded successful paths are not proof that all 221 operations were rerun on the same HEAD or that error paths, Wails, or a real provider are covered. | Verify authorization, failures, duplicate requests, lost responses, recovery, and external-dependency errors for affected paths. |
| Home | 最新統合記録では156/156 adapter経路、source-missing 0。19案は元APIがなく端末内手入力。Home製品受け入れは0/156。過去の113/156等は途中の履歴値。 | adapter実装数と画面受け入れ数を分け、全156案の保存・再読込・状態表示・幅別可読性を確認する。 |
| 安全性 | 完了判定コマンドがBash承認を通らずshell実行されていたことを特定。CLI/API/evaluatorにworkspace外の直接パス拒否を追加し、UIにも実行権限を明記。 | 文字列/path検査はbest-effortでありOS sandboxではない。動的パス・ネットワーク等を防がず、承認も求めない。外部実行境界・承認・Wails受け入れは未完了。 |
| Codex内ブラウザー | 隔離API (18090)、bridge (19148)、loopback fake provider (18081) を使い、同じCodexタブで現行dirty bundleを確認。初回/複数ターン、Ask/Planリクエスト、明示した書込み承認と拒否、Run停止を画面・DB・実ファイルで照合。同一本文・同一Idempotency-Keyの再送2回は同じRun IDを返し、Run行は1件、再送時のprovider要求増加は0。認証なしは401、別temporary workspaceへの越境promptは409でprovider要求なし。隔離Git fixtureで編集・保存したREADMEの差分がDiff UIと`git diff`で一致し、検証後に変更を戻した。今回さらにbrowser-dev bridge＋test-only API harnessで会話、承認/拒否、Shell応答喪失時のunknownロック/no-replay、SSE outage後のConnected復帰を画面とfixtureで確認。外部providerへの送信なし。 | **主要操作は部分PASS**。遅延fake provider応答中のAPI停止ではRunがinterrupted_unknown / 「Outcome needs review」となり、要求は13→14の1件だけで自動再送なし。EventSource再接続中にAPI状態がstaleなconnectedになる不具合は、ヘルス確認とEventSource再生成で修正し、API再起動時に同じタブが再読込なしでServer connected / HomeのLive updates Connectedへ復帰。pending agent Runをジョブ専用cancel APIへ送りHTTP 200でもDBがpendingのままになる問題を修正。同じタブのCancel queued操作でcancelled、DBに終了時刻、stop要求なし、provider要求14のままを確認。Askはcompleted / mode=ask / tool intents 0、Planはcompleted / mode=plan / tool intents 0で、fixtureファイル一覧に変化なし。Plan用fake応答は一般文だったため計画品質は未検証。実行中停止後の会話継続も確認。SSE smokeでresume後にactive stream=1とLive updates Connectedへ復帰。Wails packaged appは未確認。 |
| 台帳の鮮度 | `docs/autonomy/STATE.json` は2026-10-25、`docs/release-gates.json` は2026-10-24時点（23件中11 fixed/12 unverified）。どちらも今回のHEADを完全には表さない。 | このロードマップとNotion進捗シートを作業正本にし、古いPASSは変更影響を照合してから再利用する。 |
| 作業枝 | PR #81統合後の `master` は `78b3cc4`。現 `HEAD e6159f6` はmerge commitの第2親で、`git diff HEAD origin/master` は空（同じツリー）。新しい作業は未コミット差分のみ。変更は既存の復旧/Git/Run機能、bounded goal plan、完了判定の直接外部path拒否、retry上限/per-request reset、budget配線と回帰、テスト・台帳・文書を含む。すべて未コミットで保持。tracked/untracked数は本書末尾の最新確認値を更新する。ほかのworktree/未追跡データも保持。 | 対象ゲートだけを検証してから統合候補を作る。無関係な作業を一括mergeしない。 |

### Race job失敗の再確認（2026-11-04、Actions履歴の読み取りのみ）

- Run `41577256293` attempt 1 は `test race` ステップで失敗。ログの実エラーは `TestDoctorHumanOutputUnchanged` の `TempDir RemoveAll cleanup: unlinkat ... directory not empty` で、`WARNING: DATA RACE` も1200秒timeoutも確認されなかった。`cmd/createcode` は477秒で終了している。
- 同じテストの後片付けエラーはrun `41463864313` と `41466547508` にも記録され、再発していた。一方、run `41577256293` attempt 2 は通常の `test` ステップがキャンセルされ、後続 `test race` は `skipped`。これはRaceジョブが止まった証拠ではない。
- 修正は隔離テストHOME/XDG内で `go telemetry off` を実行し、`go env` が起動するTelemetry sidecarとTempDir削除の競合を避けるもの。sidecarが実際に残した個別ファイルをGitHub runnerから特定した証拠はなく、原因は高確度の診断である。以前の `TestQueueEnqueueAcceptsPrompt` のTempDir cleanup失敗は別経路で未解決。
- 修正後のActions run `41583902881` で `test race` が8分38秒、master `78b3cc4` のrun `41678722985` で9分16秒で成功。後者のmaster内容にもTelemetry隔離変更を確認した。このturnでは履歴を読み取っただけで、新しいRace jobは起動していない。

### 実行順と出口条件

| 順 | 作業 | 出口条件 |
|---|---|---|
| 0. 基準と統合 | PR #63/#80の統合点、PR #81、race-fix枝、ローカル未追跡作業を識別する。既存PASSを対象ファイル・依存・条件で対応づける。 | 現在の作業HEAD、採用commit、未統合変更、再利用/再実行するゲートがこの文書と進捗シートに一致する。 |
| 1. 接続復旧 | `desktop/README.md`のbrowser verification経路を使う。isolated DB/config/tokenでAPIとbridgeを起動し、19148を現行bundleで配信する。providerには送信しない。 | **隔離環境で接続・Home・API停止/再起動を確認**。現行bundleでは同じタブが再読込なしでLive updatesまで復帰し、unknown Runは保持、providerへの再送なし。 |
| 2. 安全と主要操作 | 認証、workspace境界、二重送信、応答喪失、復旧、承認を影響ベースで再利用/再検証し、初回接続・作業場所選択・複数ターン・ツール/承認・結果/差分・停止・再接続を同一UIで通す。 | 各フローの成功と拒否/失敗側が証拠付き。実providerの課金を伴う検証はしない。 |
| 3. 全機能棚卸し | 136 feature行、S0-S18 surface audit、53 UI acceptance行、220 API操作を横断対応づけし、未実装/部分/非接続/環境依存を修正する。 | 全行が操作可能なUI/API経路と証拠または明確な未対応理由を持つ。未対応のまま完了扱いにしない。 |
| 4. Home全案 | 156 adapter案について現実データ、手入力、空、権限不足、部分取得、通信失敗を区別し、表示密度と画面幅ごとのレイアウトを確認する。 | 156案が画面で確認済み。19案は手入力と明示され、架空値を実画面に使わない。 |
| 5. Windows日常利用 | Wails起動、設定保存、WebView、ファイル/画像添付、Shell/Git、終了・再起動後のDPAPI復旧を実環境で確認する。 | packaged Windows appで主要経路と再起動復旧を完了。Codex内ブラウザーだけでは代替しない。 |
| 6. 仕上げ | 影響範囲の回帰、起動/接続/バックアップ/復元手順、障害時の復旧手順を整理する。 | 日常利用可否を根拠付きで判定。一般公開は今回の完了条件に含めない。 |

### 2026-11-04 implementation checkpoint

Bounded-goal `--resume` is now exposed through the same atomic admission path in CLI and Desktop API. `POST /api/v1/runs/{id}/resume` accepts only a failed max-turns Run with a recorded goal and completion command. Open tool intents, unknown outcomes, active session work, and a second resume are rejected. Conversation only shows the resume action for eligible Runs. A synthetic local-provider API test completed one child Run and verified that a second request did not create another provider call; an unknown outcome is rejected before workspace access.

1. フロント実装先（Wails v3 vs 既存 Go）。RM-P2 の入口。
2. 対応 OS・配布形態（RM-P4 の範囲確定）。
3. 後方互換の方針（現状「未公開のため旧 API 互換は要件外」。公開後は方針が必要）。
4. thinking 署名 400 恒久対策（開発効率に影響。公開ブロッカーではない）。
5. 構成分離（2026-10-31 案A完了・案B第1弾完了）: サーバーは `internal/server`
   （`server.Serve`）＋ `cmd/createcode-server` に分離。案B第1弾として
   `internal/client` を追加し、`createcode run` / `chat` は
   `--server URL` / `CREATECODE_SERVER_URL` で HTTP 経由（既定は従来どおり
   インプロセス、`--local` で明示）。残り: 既定を常時HTTPにする判断
   （autostart/discovery）と、chat のストリーミング・承認ラウンドトリップ。
   CI は 4 job すべて緑（run `41258489366`、2026-11-01: `test` 5m2s で
   `go test -race` まで含む / Desktop Go 1m49s / Frontend 1m19s / Safety 54s）。
   詳細は `createcode-component-split-2026-10.md`。

A full OpenAPI operationId comparison found 10 pre-existing operations omitted from the 209-row test map. Those 10 were mapped to their existing successful endpoint tests. Git `/stage-preview` had internal logic tests but no HTTP route test, so a new endpoint regression covers worktree/index previews and invalid layers. The map now matches all 220 OpenAPI operationIds. Feature backend Status values remain unchanged; only the start/stop/resume evidence row was updated.

Frontend 363 tests and `npm run build` pass (`build` includes `tsc --noEmit`); the Conversation tests, bounded-resume store/API tests, and new stage-preview HTTP test also pass. Full `go test ./cmd/createcode -count=1 -timeout=480s` passed in 452.407s; `go test ./internal/run -count=1` and targeted OpenAPI/route/workspace-ownership tests passed. Build reports the existing HomeDashboard 535 kB chunk warning. No Race job was run. Follow-up browser and failure-path evidence is recorded below; packaged Wails and a real provider remain unverified.

Shell approval allow/deny and the bounded-goal Resume control have since been verified in the isolated Codex browser. Continue the concurrency/Run-detail and error-path audit, then the remaining 136-feature/S0-S18 and Home 156 acceptance, followed by Windows Wails daily-use and DPAPI restart recovery. Reuse old PASS records only when affected code and test conditions are unchanged; use no external provider.

### 2026-11-04 follow-up: approvals, resume, and Run/error audit

- Verification used the current Codex in-app browser on the isolated UI harness (`19149`) and API harness (`18092`), a temporary workspace/SQLite DB, a disposable local token, and no provider credentials. The user's existing browser tab at `19148` was left untouched.
- The actual ApprovalDock presented shell approval arguments. Clicking **Deny** resulted in `denied`, no marker file, and no command error. Clicking **Allow once** resulted in `approved`, one marker occurrence, and successful fixture execution. The Dock scenario seeds its approval through a test-only route and therefore does not prove the production Build-to-Dock wiring. A separate `TestBuildShellApprovalAllowAndDenyEndToEnd` passed through the actual Build handler with a local fake provider. The persistent “Always allow” UI action was not clicked; API tests cover project permission persistence and competing decisions. Packaged Wails remains open.
- In the same browser UI, a test-only fixture created a failed bounded-goal Run with `stopReason=max-turns`. Clicking **Resume goal** started a child Run and the same conversation showed **Completed**. API history confirmed the child points to the source Run; detail GETs returned durations and `pending=0`. The store/API tests reject duplicate resume (409, no second provider request), open intents, active same-session Runs, unknown outcome, and a different temporary-session owner.
- Focused Go tests passed for Run detail/404, recovery/reconcile, idempotent resend and dropped responses, same-session concurrency conflict, approval CAS, Build approval, and resume success/rejection. `go test ./internal/run -count=1` passed. The browser harness returned PASS after explicit shutdown, but emitted two `api fault status=500 title="git failed" detail="the git command could not run"` messages near the end. Source inspection found this exact error only in the `/changes` and `/diff` handlers, while the Home workspace refresh starts both requests concurrently and `shutdownSmokeServer` closes active client connections. This makes request cancellation during teardown the high-confidence cause; the logs do not identify which message came from which route, so that part remains inference. Both handlers now discard canceled requests before or after the Git command instead of logging a false 500. Focused tests for canceled requests and normal `/changes`/`/diff` behavior pass. This does not establish full Git UI acceptance. No Race job was started.
- Follow-up implementation: Run history now has a lazy **Details** control backed by authenticated `GET /api/v1/runs/{id}/detail`. The isolated Codex IAB rendered the duration, 0 tool operations, and pending=0 for the resumed child. Frontend suite passed 358/358, `npm run check`, and `npm run build`; component tests cover populated operations plus load-error/retry behavior. The browser fixture contained no tool intents, so populated operation rows were not visually demonstrated. The browser harness completed normally after cleanup. No Race job or external provider was used.
- Current finding: detailed Run data is no longer API-only. The task-center scope remains partial: canonical queue, subagents, parallel Runs, notification retention rules, and broad task-center acceptance are still open. Real-provider failures and packaged Wails remain unverified.
- Remaining gates are unchanged: the rest of 136 feature rows and S0-S18, Home's 156 screen proposals, all API authorization/failure/response-loss branches, Wails packaged daily use, and Windows DPAPI restart recovery. No product or backend Status was upgraded from this checkpoint alone.

### 2026-11-04 continuation: production Build-to-ApprovalDock browser path

- The isolated Codex in-app browser used the actual `runPromptCore` path in Build mode with a loopback fake provider and a disposable workspace. The provider returned one Bash tool request; the real Pending approvals dock displayed `echo approved>production-approval-marker.txt`.
- After inspecting the command, **Allow once** completed the Run. The conversation showed Completed with one Bash tool activity, the workspace marker contained `approved`, and the fake provider recorded two requests (tool request and final response). This verifies production Build-to-ApprovalDock wiring in the browser harness; it does not verify packaged Wails or a real provider. No external provider or Race job was used.
- The P1 workflow remains partial. Ask/Plan, broader multi-turn/tool-result/Diff, cancellation and reconnect/recovery, and packaged Windows Wails acceptance remain open. This evidence does not upgrade the feature ledger's general status.

### 2026-11-04 continuation: attachment audit

- Source inspection confirms the Composer has a Wails multi-select native picker rooted at the active workspace, a browser file-input fallback, workspace-bound text/image rendering, image previews, and explicit text/image limits. Existing tests cover the native picker, rendered attachment API, image parts, and workspace authorization; no packaged Wails acceptance was found in this slice.
- Browser uploads accept UTF-8 text/code (1 MiB per file, 5 MiB total) and PNG/JPEG/WebP/GIF (4 images per message, 10 MiB each, 20 MiB total). PDF and Office formats are explicitly rejected as not extracted. Web retrieval was not assessed here.
- Reproduced the multi-turn failure through the production `/api/v1/prompt` handler with a local fake provider: after the first image prompt, follow-up history omitted both the image and the original user text. This was caused by persisting only a synthetic browser-upload path, then attempting workspace-only image hydration; the history hydration also replaced the text content with an availability note.
- Added session-scoped inline image storage keyed by message/attachment, hash-addressed browser-upload references, follow-up hydration of original text plus image bytes, and portable export/import of the bytes. Message foreign keys remove image data on rewind/delete, and reads are scoped to the owning session. Regression coverage now checks two-turn provider history, cross-session isolation, export/import, and rewind cleanup.
- Targeted tests use the production prompt path with a disposable local fake provider and pass. This is backend/API evidence; the browser's native file chooser, browser file-input interaction, and packaged Wails picker have not been exercised. PDF/Office extraction remains unsupported; do not add it without a separate format/size/security contract.
- Continue the remaining feature-136/S0-S18 audit after validating this storage change against the session package and related prompt/image tests. No Race job or external provider was used.

### 2026-11-04 continuation: New section response-loss recovery

- Added React DOM/App-remount integration cases using the isolated bridge fixture. One drops the session-create response, then makes the operation status available after remount; the original New section becomes the same session, the draft is restored, no second session is created, and the first prompt is not sent automatically.
- A second case drops the first-prompt response and keeps operation status unknown across remount. It verifies the exact draft is restored and another send is blocked. The test uses a recovery scope different from the API base URL, which reproduced two defects: the recovered session's draft/protection marker used the wrong key, and conversion of the active New section left Home selected. Both are fixed by keying draft/pending state to the API URL and selecting the recovered session tab when it replaces the active New section.
- The first full frontend suite run found test-fixture leakage: a preceding test released a blocked session-create promise after restoring global `fetch`, allowing its late Prompt request to be counted by the next test. That fixture now settles as an ambiguous response before teardown. The affected three tests and the final full frontend suite pass (360/360); `npm run check` and `npm run build` also pass. The build reports the existing HomeDashboard chunk at 535.46 kB, above Vite's 500 kB advisory threshold.
- The App-remount cases are React DOM evidence over an isolated fake bridge/API. By themselves they do not prove process termination or packaged Wails behavior. No Race job or external provider was used.
- Added a separate production HTTP-handler regression using a disposable SQLite file and local fake executor: create a temporary session, accept its first prompt, discard that response, close the Store/server, reopen them, query both operation-status endpoints, then retry the same prompt key. Both stored outcomes survive the SQLite reopen and the executor count stays at one. This is stronger persistence evidence than an App remount, but the simulated boundary is Store/server close-open inside one test process, not OS process termination or packaged Wails; the client response was discarded after receipt rather than lost in a real network fault. No Race job or external provider was used.
- Added a hard process-boundary regression: a child process serves the real HTTP handler and SQLite store; a local proxy forwards the first prompt while the fake executor writes one side-effect marker and blocks; the parent kills the child before a response is returned, so the client sees 502. After reopening the same DB in a new process, create status remains `response-stored`, prompt status remains `in-progress`, and retrying that prompt key returns 409 without another marker. `-count=3` passed. No Race job or external provider was used.
- The 363-test frontend run verifies expiry handling after an App remount: when the saved first-prompt record is older than the idempotency TTL, the recovered session shows that the outcome is still unknown, skips querying the expired operation key, and refuses a later send without creating a second session or prompt. This is React DOM evidence for the UI fail-closed behavior, not packaged Wails/DPAPI restart. The build (including `tsc --noEmit`) passed; the HomeDashboard chunk is 535.46 kB, above Vite's 500 kB advisory threshold. No Race job or external provider was used.
- Server TTL audit: `IdemTTL` is 24 hours. An expired prompt idempotency record, even one with a stored 200 response, is deleted and `/operations/prompt/{key}` returns `unknown`; the new production-handler regression and the sibling create-session status tests pass. The server does not promise duplicate suppression beyond 24 hours, so the UI keeps an expired unknown prompt locked and asks the user to inspect the session before continuing. Packaged Wails/DPAPI restart remains open. No Race job or external provider was used.
- The route-status matrix exposed two UI defects. A scoped `403` from approvals was treated as missing credentials, dropping the whole connection; it now reports partial API availability and leaves other controls usable. A `401` correctly blocks new work, but the New section hid the authentication reason; it now displays token/reconnect guidance and preserves the draft with send disabled. A route-level `503` remains partial and does not trigger credential reconnect. The three React DOM regressions pass; API/safety classifier tests also pass. Full frontend suite passed 363/363, and `npm run build` (including `tsc --noEmit`) passed. HomeDashboard remains 535.46 kB, above Vite's 500 kB advisory threshold. These are fixture/API checks, not browser/Wails acceptance of the full recovery matrix. No Race job or external provider was used.
- Validation: the store-reopen regression passed alone; paired with `TestScreenshotEndpoint`, both passed in 2.0s. The initial broad run used an explicit 300s test timeout and expired with its final stack in `TestScreenshotEndpoint` during SQLite search-index initialization. An instrumented full rerun with a 600s timeout completed with exit code 0; `go test -list '^Test'` reported 547 top-level tests before the hard process-boundary regression was added, and `TestScreenshotEndpoint` passed in that full run. The new process-boundary test passed three consecutive targeted runs. On 2026-11-04, the full `cmd/createcode` package passed after the process-boundary and TTL regressions (`go test ./cmd/createcode -count=1 -timeout=600s`, 249.369s); `go vet ./...` and `go build ./...` also passed. No individual long-running test was reproduced. No Race job was run.

### 2026-11-04 continuation: browser operation and recovery smoke

- Ran the opt-in `TestDesktopBrowserHarness` through Codex Computer Use using a disposable workspace/SQLite store, synthetic bearer token, local fake runner, and browser-dev bridge (`19287` → API `18092`). No provider credentials were read and no external provider was contacted. The harness passed and was explicitly shut down; the browser-dev bridge was stopped and ports `18092`/`19287` had no remaining listeners.
- In the actual browser UI, a fake conversation completed with the expected local-validation response. Test-only shell approval fixtures were resolved through the UI: **Allow once** created the expected marker; **Deny** completed with no marker. These are UI-to-fixture checks and do not replace the separate production Build-to-ApprovalDock test above.
- Dropping one Shell input response produced the explicit “delivery is unknown” warning and resume lock. The fixture trace recorded one accepted input with the client response dropped; the marker existed exactly once. After inspecting the terminal output, the UI’s “I checked terminal output; resume input” action released the lock; no resend was made.
- With only SSE interrupted and REST available, the browser showed event reconnecting while the local conversation request still completed. Resuming the SSE endpoint restored one active server stream and Home’s **Live updates Connected** state. The harness recorded 19 event-stream requests with empty `Last-Event-ID` headers while durable session history had IDs 1–11. Source inspection explains this: the frontend probes the healthy API and creates a replacement EventSource, then its `onopen` reloads the session's saved event history from `since=0`. A React DOM regression now asserts that this reopened stream fetches durable history and renders an event missed during the gap (ID 42); the focused New-section/App test file passed 42/42, the full frontend suite passed 363/363, and `npm run check` passed. Thus empty reconnect headers are expected for this replacement-stream path, and frontend history catch-up is verified at DOM level. The live browser's exact recovered event rows and packaged Wails/WebView2 behavior remain unverified.
- This was browser-dev over local synthetic fixtures, not the packaged Wails/WebView2 app. No Race job was run. Full Go package, frontend, vet, and build results are recorded above; this smoke does not change the overall partial acceptance or the 136-feature/Home acceptance denominators.

## 統合時点の記録（2026-11-03）

| 項目 | 現在確認できた事実 |
|---|---|
| 利用可能性 | **未受け入れ**。認証・作業フォルダ境界・重複実行・復旧・承認の対象Go検証とフロントエンドテストは通ったが、全体の主要操作を同一の現行UI上で完了できた証拠はない。GitHub Releasesに公開済みリリースはない。 |
| master との統合 | PR [#80](https://github.com/nemuio-o/createcode/pull/80) は `220d271` として `master` にマージ済み。統合候補のコード変更を含み、PR CI 4/4成功。確認時点でローカル検証HEAD `4a44adb` は `origin/master` の祖先で、ツリー差分はない。 |
| 現在の作業ツリー | Homeの全156案対応は `263c9cf`、Notebook数値ID解決は `c4778ff`。PR #41の認証/承認変更、PR #61の設計文書、PR #79のHome変更はいずれもPR #80までに `master` へ統合済み。既存Go/Frontend/CIのPASSは対象コードの変更有無と個別の受け入れ証拠を分けて扱う。 |
| Home設計・実装 | 現候補のデータアダプター経路は **156/156**、source-missingは0。うち19案は元データAPIがないため端末内の手入力、W25-B/Cは診断APIと端末内の疎な履歴を使う。自動取得・独立検証済みとは限らない。製品受け入れは別管理で、記録は **0/156**。 |
| 現行Home PR | PR [#79](https://github.com/nemuio-o/createcode/pull/79) は `cdbcb54` でHome feature線へマージ済み。Actions 4/4成功を確認済み。展開表示の期間フィルター・選択コミット差分プレビュー、実ブラウザー/Windows Wails受け入れは未完了。 |
| PR #41 / #61 | PR #41の未重複認証・スコープ変更 (`94b6086`) とPR #61の13設計文書 (`5df6134`) は、PR #80を通じて `master` へ統合済み。競合した旧実装は現行のowner/session境界とdeny-chain処理を保って解決した。 |
| release gate台帳 | `docs/release-gates.json` は2026-10-24時点の `not_releasable`。23件中11件が `fixed`、12件が `unverified`。固定PASSは関連コード・依存・条件を候補差分と照合してから再利用する。 |
| Desktop配布 | `scripts/build-desktop-release.ps1` と `scripts/Start-CreateCode.ps1` が存在し、CLI server＋Wails appのWindows x64 ZIPとSHA-256を生成する経路は実装済み。クリーン環境でのZIP生成・展開・起動・WebView2・復旧は未確認。署名なしZIPが現行方針。 |
| ローカル接続 | 2026-11-03に隔離検証DBを保ったままAPIを統合済みコードで再起動。`19148` の配信ファイルを現行ビルド `index-fmvJ__Mq.js` へ更新し、HTTP 200・bundle取得・`configured=true` / `connected=true` を確認。Codex Computer Useはカーネル初期化で `os error 3`、Codex panelへのタブ表示はqueuedのため、再読み込み後の画面操作・スクリーンショットは未確認。開発接続はWails配布物の証拠ではない。 |

現時点の目標は一般公開ではなく、ユーザーが日常の作業に使える状態にすること。対象範囲はHome 52種×3案すべて、統合対象はHome feature線の全変更とする。日程は統合差分と残作業の見積り後に設定する。

## 0. 結論

現状は主要なユーザー操作を端から端まで完了できる証拠がなく、実用状態とは判定できない。Home feature線の全変更を統合対象に含め、実用性の必須経路を検証する。既存の合格証拠は、関係する実装・依存・設定が候補で変更されていないことを確認できれば再利用する。

**完了基準はWindows Desktop上で使えること。** ZIPの一般公開やGA判定は今回の完了条件から分離する。現行リポジトリにはWails Desktopを含むWindows x64 ZIPの生成スクリプトがあるが、実行成功・クリーン環境導入・Wails上の受け入れは未確認。

### 2026-10-29 の歴史的スナップショット

| 項目 | 確認結果 |
|---|---|
| GitHub 既定ブランチ | origin/master、HEAD 6af35c1 |
| この作業ブランチ | autonomy/goal-loop-hardening-20261023、HEAD dd577b9。本書作成前の基準点で、origin/master に対して 180 コミット遅れ、追跡先ブランチに対して 8 件先行。リリース候補ではない |
| 独自コミットの範囲 | Home、Diagnostics、UI/API 安定性など。origin/master との差分は 105 ファイルあるため、8 件をそのまま採用せず、機能ごとに照合・移植する |
| Open PR #41 | [PR #41](https://github.com/nemuio-o/createcode/pull/41) は open、base が古い review/createcode-current、mergeable=false。セキュリティ修正を含むため現行 master と重複・欠落を照合する |
| Open PR #61 | [PR #61](https://github.com/nemuio-o/createcode/pull/61) は draft、base=master、docs-only のホームウィジェット設計。実装ではなく、リリースの動作ゲートにはならない |
| リリースゲート台帳 | origin/master の docs/release-gates.json は 2026-10-24 更新。not_releasable、23 件中 11 件 fixed・12 件 unverified。fixed の証拠も最新候補 HEAD の合格を意味しない |
| 未検証の機能ゲート | G-PB-01〜12（Web取得・検索、TODO/計画、手動compact、@メンション/ファイルツリー、OS通知、headless JSON、外部ディレクトリ許可、Plan承認、MCP OAuth、native provider/認証保存、画像入力） |
| 配布の決定 | origin/master の D6 は GitHub Releases の Windows x64 ZIP、署名なし、SHA-256 必須、installer/MSI/MSIX/winget/scoop と自動更新なし |
| 配布実装の境界 | origin/master の cmd/release は CLI exe を生成する。Wails Desktop の exe/リソースを含む配布物、実際の GitHub Release、クリーン環境での導入・復旧は未確認 |

このスナップショットは本書作成直前の記録で、HEAD dd577b9・8件先行の数値は本書自身のコミットを含まない。現在の作業ブランチは本書コミットを含め追跡先に9件先行している。進捗の根拠に使うときは、対象ブランチ・コミット・dirty 状態を再取得する。

## 1. 利用可能化の範囲

今回の目標として次を確定する。

- **統合範囲:** `master`からHome feature線への全変更、PR #79のマージ済みコード、PR #41と#61の未重複変更、ロードマップ変更を統合候補に含めた。候補HEADは `5df6134`。実装・検証は継続する。
- **Home:** 52種×A/B/C全156案に案別アダプター経路を用意する。情報が存在しない19案は端末内手入力として明示し、実測値・自動接続と誤認させない。未接続・未許可・空・部分取得・失敗を区別する。
- **必須の動作確認:** 認証、作業フォルダ境界、重複実行防止、応答喪失後の復旧、承認フロー、主要なユーザー操作を端から端まで確認する。
- **主要経路:** 初期設定、接続、プロジェクト/作業フォルダ選択、依頼送信、複数ターン会話、ツール実行と承認、結果/差分確認、再接続・復旧までを実アプリで通す。
- **一般公開:** GitHub Releases、署名、更新方式、サポート、公開日は利用可能化後に別途決める。

## 2. フェーズと出口条件

| Phase | 作業 | 完了条件 |
|---|---|---|
| U0 統合基準 | Home feature全変更、PR #79、PR #41/#61の未重複変更を統合し、Home adapter / 履歴とNotebook修正を `263c9cf`, `c4778ff` へ追加。 | **完了**。PR #80 が `220d271` として `master` へマージされ、Actions 4/4成功。|
| U1 合格証拠の再利用 | 過去のPASSについて、対象コード・呼び出し関係・共有部品・API/schema・設定/lockfile・テスト条件を差分と照合する。 | 認証/session/workspace境界は統合候補で変更されており、全Go suiteを再実行してPASS。関連コード・依存・条件が不変の過去PASSは維持する。release-gate 23行の依存範囲マッピングは部分確認で、未確認をPASSへ昇格しない。手動UI/Wails証拠は現bundle/環境に一致することを確認できない限り視覚受け入れへ流用しない |
| U2 安全性・実行信頼性 | 認証、作業フォルダ境界、重複実行、応答喪失後の復旧、承認を検証。 | **PASS**: `go test ./... -count=1` が全package成功（`cmd/createcode` 475.009秒）。認証/Workspace所有権・スコープ、idempotency replay/mismatch/in-flight/storage failure/client abort/status照合、Recovery、Approvalの対象テストを含む。先行の並列試行で子プロセス停止テストが一度失敗したが、単独・package再実行と今回の全体実行で成功。初回失敗の原因は未特定。 |
| U3 AIエージェント主要操作 | 初期接続、作業場所選択、依頼送信、複数ターン、ツール/承認、結果確認、キャンセル、再接続を同一UIで通す。 | **部分確認**: 隔離Codexタブで初回/複数ターン、承認/拒否、停止、Run履歴、同一キー再送、認証なし401、workspace越境409、Diff UIを確認。遅延provider応答中のAPI停止ではunknown結果が保持され、自動再送なし。修正後はAPI再起動から同じタブが再読込なしでServer connected / Live updates Connectedへ復帰。Wails packaged appは未確認。 |
| U4 Home全156案 | 案固有のadapter経路は156/156。今回の19案は元データAPIがなく手入力、W25-B/Cは診断API＋端末内の疎な履歴。 | 2026-11-04のフロントエンド全363テストと本番ビルド（`tsc --noEmit`込み）PASS。adapter/schema/視覚プリミティブの自動検査は通過。実ブラウザーでのmin/rec/exp、保存後の再読込、画面幅別の確認は未完了。手入力19案は実測・自動接続として表示しない |
| U5 デスクトップ利用受け入れ | Windows Desktop/Wailsで小窓・最大化・再起動・接続切断・復旧を含む主要操作を確認する。 | 実アプリ上で日常作業を完了し、証拠が同じ候補HEADに紐づく。ブラウザー検証とWails受け入れを混同しない |
| U6 全体回帰・利用準備 | 変更影響マップに応じて検査を再実行し、既知問題・起動手順・設定・バックアップ/復元を確認する。 | 必須操作と影響ゲートがPASS。未解決は利用者影響、回避策、次の修正を明示 |
| P7 公開判断（後続） | 利用可能化後に公開範囲、配布、署名、更新、サポート、公開日を決める。 | 公開する場合は別途リリース候補・成果物・公開ゲートを定義 |

## 3. 受け入れの証拠ルール

- 自動テスト、API、ブラウザ DOM、実 Wails、配布 ZIP は別の証拠として記録する。ある層の合格で別の層を完了扱いにしない。
- 古い合格は一律失効にしない。テスト対象だけでなく呼び出し元/先、共有部品、API/schema、認証/認可、生成物、設定/依存lockfile、テスト条件をゲートごとに依存マップへ記録する。候補差分が依存範囲に触れず、元のcommit・実行条件・結果ログを確認できる時は再利用PASSにする。依存範囲が不明、環境が異なる、または広域共通部が変更された場合は再実行する。
- 現HEADで実行した検証にはcommitとdirty状態を残す。再利用PASSには元commitと一致した対象ファイルを記録する。関連コードが変わったゲートだけ再検証し、無関係な合格は保持する。
- UI の確認には空・ロード中・成功・エラー・無効状態を含め、主要操作ごとのスクリーンショットを保存する。
- provider 動作確認はテスト用またはローカルの互換 provider と分けて記録する。外部課金を伴う実 provider 試験は、範囲と上限が決まった場合にだけ行う。鍵や秘密はログ・スクリーンショットに含めない。
- 結果が不明な副作用は成功/失敗と決めつけず、照合できるまで再送しない。
- 失敗時は原因と修正を記録し、修正後は影響する同一ゲートを再実行してからコミットする。

## 4. 今の利用可能化ブロッカー

1. **Home adapterは全案にあるが、19案は手入力に限られる。** `source-missing=0` は自動接続や製品受け入れを示さない。入力編集・保存、各案の意味、表示密度、空/無効/失敗時の表示を実画面で確認する。
2. **主要経路は部分受け入れ。** 初回/複数ターン、承認/拒否、停止、同一キー再送、Run差分の保存・表示は隔離UIで確認済み。認証なし401と別workspace拒否409はAPIで確認し、応答喪失復旧は自動テストで確認。遅延provider応答中のAPI停止でinterrupted_unknown表示と自動再送なしを画面・SQLite・provider数で確認した。API再起動後とSSE-only interruption後、同じタブのHomeがLive updatesへ復帰することを合成ブラウザーで確認。SSE reconnectはEventSourceを作り直し、onopenでsession event historyを`since=0`から再取得する設計で、追加DOM回帰では履歴中の取りこぼしイベントが再描画された。Wails packaged app受け入れは別途行う。
3. **過去PASSの影響範囲は部分確認。** 今回変更のあった認証・session/workspace境界などは統合候補で全Go suiteを実行済み。関連コードが不変の過去PASSは保持する。全release-gates行の依存マッピングと、UI/Wails証拠の再利用可否は別途確認する。
4. **Wails利用受け入れが未確認。** Desktopビルド経路はあるが、実アプリ上の一連の作業、接続断や再起動後の復旧は未確認。

## 5. 利用可能化の完了定義

次を同一の統合候補で満たした時点で「日常利用可能」とする。一般公開は別判定にする。

- Home feature線の全変更が統合候補に含まれ、競合・重複・相互作用が確認済み。
- 認証と作業フォルダ境界が正しい主体/範囲でのみ許可し、拒否ケースも確認済み。
- 同じ依頼・操作の再送や応答喪失で重複実行/重複副作用が起きず、不明結果を照合・復旧できる。
- 承認/拒否がツール権限に反映され、UI・API・保存されたRun状態が一致する。
- 簡単な会話、複数ターン会話、ツール利用、結果/差分確認、キャンセル、接続復旧を実アプリで完了する。
- Homeの全156案に実データadapterがあり、各案の取得・変換・空/未接続/部分/失敗状態を検証済み。架空値は使わない。
- 過去PASSは影響マップに基づき再利用または限定再実行され、未確認ゲートと環境依存の未確認事項を明示する。
- 起動・接続・設定・バックアップ/復元の実利用手順を確認し、既知の重大問題に回避策または修正計画がある。

## 6. 次に着手すること

P0 ID15–21を評価し、完了判定の直接外部path拒否、retry上限/per-request reset、ツール一括応答での実行上限、並列/委譲AgentとACPへのbudget配線を追加した。Settings > Models に予算値の読み取り表示を追加した。ID22のsmall/medium/large自動戦略をCLI、HTTP、ACP、スケジュール、parallel、GitHub、子Agentの各prompt入口へ適用した。まだサイズ選択/表示UIはなく、分類品質・Wailsは未検証。ID23ではCLI、対話、スケジュール、サーバーのTaskTool子Agent Runを共有ledgerへ親子リンクし、ID24のplan personaにMarkdown限定の書き込みを適用した。ID27は同一セッションの子Run一覧、依頼文、状態、結果を親Run詳細APIとConversationのDetailsに表示する。ID28はCLI `parallel --json` の集約が現行実装・単体テストで確認できるが、デスクトップの並列実行UIおよびHTTP集約経路はない。build personaの委譲書き込みは個別承認が未実装なので読み取り専用を維持する。残課題は子Run単位の停止/再開/復旧、親子利用量集計、並列画面/API接続、GitHub/ACP経路差、Settings編集、token overshoot、retry対象エラー分類、completion-checkの承認/sandbox境界。次はP1 ID25/26/29/30の並列・依存関係・衝突防止を監査し、136 feature台帳とS0–S18面、Home 156案、220 API操作、Windows Wailsの日常利用・添付・Shell/Git・DPAPI再起動復旧を進める。browser-dev接続復帰は確認済みだがWails/WebView2とは別ゲートで確認する。過去PASSは関連コード・依存・条件が不変なら再利用し、変更範囲のみ再実行する。外部providerへは送信しない。

### 2026-11-04 continuation: active-run instruction injection (feature ID5)

- **Cause:** the Agent loop and authenticated `/api/v1/inject` endpoint already existed, but the desktop composer routed every send to `/prompt`. Sending during an active Run therefore conflicted instead of adding the text to that Run. The prior feature ledger had marked the backend feature implemented while leaving its desktop/API/behavior evidence blank.
- **Change:** active text sends now include the live `runID`, use `/inject`, and keep a stable idempotency key. API admission checks the session and temporary-workspace owner and confirms that the named Run is still active. The Agent only accepts text while its loop is active. On a successful final model response, it atomically checks the inbox and makes another model request for accepted input before closing the Run; this avoids accepting text in the gap between a final response and Run shutdown.
- **Recovery and duplicate protection:** the UI stores the exact pending instruction and key in a separate encrypted `live-injection` recovery record. After restart it checks operation status before any retry, refuses to retarget an unknown result to another Run, and expires the record at the API's 24-hour idempotency limit. Active-Run injection is text-only; attachment, queued, and pending Runs stay unavailable for this action.
- **Evidence:** `npm test` passed 369/369, `npm run check` and `npm run build` passed, and the desktop module `go test . -count=1 -timeout=600s` passed (5.404s). Before the final-response hardening, `go test ./cmd/createcode ./internal/agent -count=1 -timeout=600s` passed (400.552s for `cmd/createcode`, 6.057s for `internal/agent`). After hardening, the complete `internal/agent` package passed (5.837s) and the focused injection HTTP tests passed (0.689s). The API integration uses a blocking local fake provider and verifies the next model request contains the added instruction while replay does not make another provider request. React DOM tests verify accepted/rejected outcomes, lost responses, restart recovery, and no duplicate prompt. `git diff --check` found no whitespace errors. The production build passes with the existing Vite chunk-size advisory.
- **UI and limits:** Codex in-app browser connection succeeded in a newly opened hidden tab at the local app. It showed a connected server but only completed Runs; no active injectable Run was present, so the UI send action was not exercised there. Packaged Wails/WebView2 remains unverified. At hard turn/step limits, after cancellation, or when provider calls fail, accepted text can remain in history without being acted on; the UI directs the user to inspect Run history when no next model request occurs. No external provider or Race job was used.
- **Ledger:** ID5 remains backend `implemented`; DesktopImplementation and APIConnection are assessed, BehaviorVerification is `PARTIAL`. At this checkpoint, the counts are 20/136 DesktopImplementation, 20/136 APIConnection, and 18/136 BehaviorVerification; 116 implementation/API rows and 118 behavior rows remain open. This checkpoint does not mark the whole product usable.
- **Next:** ID9 concurrency-limit audit and remediation are recorded below. Continue with P0 ID10, Run-state detail, while preserving PASS records whose dependencies and test conditions are unchanged.

### 2026-11-04 continuation: server-wide concurrency limit (feature ID9)

- **Cause:** the server semaphore already guarded sync/async prompts, resume, and shell-comment execution. `/api/v1/parallel` called the runner directly, `/api/v1/queue/run` entered `ledger.Work` without reserving capacity, and scheduled work ran outside the semaphore. Background queue workers claimed a job before waiting for capacity, so cancellation during that wait could leave an unstarted job marked `running`. The parallel/settings endpoints also reported resolved config rather than the actual live `serve --max` value.
- **Change:** each parallel task now acquires the same server semaphore; queue/run reserves a slot before `ledger.Work`; the scheduler skips a tick when no slot is free, before claiming due schedules; queued workers reserve capacity before claiming and use the server's per-session run lock. Terminal job status is written through a detached, bounded settlement context, including cancellation. Parallel/settings report the live semaphore capacity.
- **Evidence:** focused tests passed for `/parallel` capacity enforcement, queue/run saturation without claiming a job, retrying the same idempotency key after a 503, queued-worker cancellation before admission, terminal cancellation settlement, scheduled-job pending state under saturation, and the existing prompt admission limit. The focused command from `cmd/createcode` passed (9 selected tests, 2.964s). Full `go test . -count=1 -timeout=600s` from `cmd/createcode` passed (252.398s). `git diff --check` passes. No Race job or external provider was used.
- **Limits:** this is a per-server-process cap. Separate standalone CLI/server processes have independent semaphores; cross-process aggregate limiting is unverified. There is no separate desktop control for this value; it remains configured through `serve --max` or `serve.max_concurrency`. Packaged Wails remains unverified. Feature ID9 stays backend `implemented`, with partial behavior evidence rather than product-level acceptance.
- **Ledger:** ID9 adds one assessed row to DesktopImplementation, APIConnection, and BehaviorVerification. Totals are now 21/136, 21/136, and 19/136 respectively; 115 implementation/API rows and 117 behavior rows remain open.
- **Next:** audit P0 ID10, Run-state detail. Continue remaining feature and Windows acceptance without starting Race jobs.

### 2026-11-04 continuation: Run detail and status surface (feature ID10)

- **Current path:** `status --session/--run` and `GET /status` expose Run/job/live state. Conversation Run history shows current state and prompt; its lazy Details panel calls the authenticated `GET /api/v1/runs/{id}/detail` route and shows duration, tool outcomes, and unresolved-intent count. Load errors remain visible with Retry. The API returns the Run, intents, duration, pending count, and tool counts; unknown Runs return 404.
- **Authorization and failure handling:** `/runs/{id}/detail` is behind the owner guard. The existing workspace authorization test checks that another temporary-workspace owner receives 404 and cannot read the Run. Component tests cover lazy loading, populated operations, pending warning, load failure, and retry. The isolated Codex IAB fixture previously rendered a completed child Run's details (duration, zero operations, pending=0); the browser fixture had no populated intent rows.
- **Evidence:** focused `internal/run` tests (`TestGetRun`, `TestListIntentsByRun`, `TestRunDetail`) passed (1.235s). `TodoCard.test.tsx` passed 6/6 (2.337s). Full frontend suite 369/369, `npm run check`, and `npm run build` had passed after the current Run-detail and active-injection code was present; full `cmd/createcode` package passed (252.398s) and includes the owner-authorization/detail endpoint regressions. No external provider was used.
- **Limits:** BehaviorVerification remains `PARTIAL`: the browser UI check used a synthetic Run with no populated intents, so populated detail rows have component-test rather than browser evidence. Packaged Wails/WebView2 and live error/stop-state presentation remain unverified. The CLI detail output was source-inspected; there is no dedicated status-command output regression test.
- **Ledger:** ID10 remains backend `implemented`; DesktopImplementation and APIConnection are assessed, BehaviorVerification is `PARTIAL`. Totals are now 22/136, 22/136, and 20/136 respectively; 114 implementation/API rows and 116 behavior rows remain open.
- **Next:** see the goal-plan/retry checkpoint below; continue with P0 ID21 and keep the remaining feature and Windows acceptance gates open.

### 2026-11-04 continuation: goal plan, completion command boundary, and retry limits (IDs 15–17, 19–20)

- **Goal plan (IDs 15–16):** New Section and existing-session composers expose collapsed goal/automatic-continuation controls. The goal and completion command are stored in encrypted New Section recovery; active Runs lock edits. Auto continuation is opt-in and limited to 2–100 turns; the server rejects values above 100. React tests and a local connected Codex browser verified the UI and payload. The browser harness injects a fake async runner, so this does not prove the production run loop or async Run-plan persistence in that path. Existing endpoint regression covers synchronous Run-plan persistence.
- **Completion command (ID17):** source review found `DoneEvaluator` invoked `RunShell` directly, bypassing the Bash approval path and workspace direct-path check. CLI startup, API admission, and the evaluator now reject command text that directly names a path outside the workspace/allowlist. UI guidance states that this runs with the application's OS permissions and without tool approval. This check is best effort; it is not an OS sandbox and does not stop computed paths, network access, or other process-authority side effects. Goal/completion acceptance remains partial until its execution boundary is resolved.
- **Retry (IDs 19–20):** `CREATECODE_RETRIES` defaults to 0 and now clamps at 3 additional attempts per model. A successful response resets the retry budget for the next provider request, fixing the prior per-run counter behavior. Backoff is bounded at 30 seconds; fallback switches once and has its own retry budget. One failed request/fallback episode can make up to 4 primary plus 4 fallback calls. Root and Desktop READMEs describe the setting and billing uncertainty. Permanent and transient provider errors are not yet classified separately; retrying ambiguous transport failures can duplicate inference charges.
- **Focused evidence:** `go test ./internal/core -run 'TestRunTurns|TestDoneEvaluator' -count=1`, `go test ./internal/agent -run 'TestRetry|TestRetries|TestSetRetriesCaps|TestAgentUnknownUsage' -count=1`, `go test ./cmd/createcode -run 'TestRetriesFromEnv|TestPromptEndpoint(RejectsCompletionCommandOutsideWorkspace|AcceptsGoalPlanAndPersistsIt|RejectsGoalPlanAboveTurnLimit)' -count=1`, `npm run check`, `npm run build`, and `git diff --check` passed. Vite reports the existing 535.46 kB HomeDashboard chunk advisory. No full suite, Race job, real provider, or packaged Wails run was performed in this slice.
- **Ledger:** rows 15–17 and 19–20 were assessed without changing backend Status. Counts are DesktopImplementation 27/136, APIConnection 27/136, BehaviorVerification 25/136; 109 Desktop/API rows and 111 behavior rows remain. All five behavior results remain partial; no product-level P0 completion is claimed.
- **Next:** ID21 budget handling and ID22 task-size defaults are wired across the identified run entry points, but their behavior remains partial. Next assess P1 ID23/24 child-agent usability and safety, while retaining token overshoot, parent-child accounting, retry error classification, completion-check authority, and Settings editability as open work. Continue the 136-feature, 220-operation, Home 156, and packaged Windows gates.

### 2026-11-04 continuation: inference and execution budgets (ID21)

- **Finding:** `Agent.loop` counted provider iterations, so one response containing several tool calls could execute more tools than `budget.steps`. A cancellation during a batch could also leave unanswered tool-call IDs in the persisted transcript.
- **Change:** the run now counts actual tool invocations and rejects the remaining calls when the step cap is reached. It records explicit non-executed tool results for the rest of that response; cancellation does the same for calls not yet started. The existing provider-turn cap remains, now reported accurately as `agent turns`.
- **Config wiring:** `TaskTool` child Agents receive `budget.tokens`; `parallel` builds its shared pool from resolved `cfg.BudgetTokens`; ACP resolves workspace token/step budgets per session. These use the appropriate config for their run entry point. Parent and child usage remain independent and child usage is not aggregated into parent totals.
- **Token limit semantics:** known usage is checked before admitting the next provider request. A request admitted below the threshold can push usage over it; concurrent in-flight parallel requests can overshoot further. This is an inference-usage stop threshold, not a hard dollar cap.
- **Surface finding:** CLI config/env are usable controls. `/api/v1/settings` only returns resolved values; Settings > Models now shows them read-only and editing remains in server-side CLI/config. Packaged Wails was not tested.
- **Evidence:** `go test ./internal/agent ./internal/config ./cmd/createcode -run 'Test(SetMaxSteps|CancelledToolBatch|ApplyPromptStrategy|SubAgentRuntime|ParallelUsesProjectTokenBudget|ResolveBudget)' -count=1` passed with a local fake provider only. It verifies multi-call batch cap, cancellation recovery transcript, subagent wiring, project-config enforcement in parallel, and config precedence. No Race job or external provider was used.
- **Ledger:** ID21 remains backend `implemented`; DesktopImplementation, APIConnection, and BehaviorVerification are assessed as `PARTIAL`. This follow-up also closes the previously missed ACP workspace budget wiring. ID22 is assessed as `PARTIAL` in all three dimensions. Totals are Desktop 29/136, API 29/136, behavior 27/136; 107 Desktop/API rows and 109 behavior rows remain open.
- **Next:** decide whether server-side budget editing belongs in Settings and aggregate child usage. Continue with P1 ID23/24 and the remaining gates.

### 2026-11-04 continuation: automatic task-size strategy (ID22)

- **Finding:** the deterministic classifier and strategy existed, but only the HTTP prompt path applied them. CLI, interactive chat, child agents, schedules, parallel tasks, GitHub flow and ACP had no effective task-size defaults.
- **Change:** all identified run entry points now apply the same strategy. Explicit step budgets override size defaults; non-empty `CREATECODE_RETRIES` overrides automatic retry count. ACP receives workspace-resolved budget limits and can distinguish an explicitly configured zero retry value.
- **Evidence:** `go test ./internal/acp ./internal/agent -count=1` passed, including synthetic tests for small-task 8-call cap, large-task strategy, explicit step override, explicit retry zero, workspace-specific step limits and token stop threshold. `go test ./cmd/createcode -run 'TestApplyPromptStrategy|TestSubAgentRuntime' -count=1` passed; existing size/classifier unit tests are included. No real provider, Wails/WebView2 or Race job was used.
- **Limits:** the heuristic uses prompt length, line count and scope keywords; representative-task classification quality is unmeasured. There is no manual `--size`/UI override or visible chosen-size label. A configured step limit overrides automatic size limits by design.
- **Ledger:** ID22 remains backend `implemented`, with DesktopImplementation/APIConnection/BehaviorVerification set to `PARTIAL`. No product-level acceptance is claimed.
- **Next:** P1 ID23/24 child-agent generation and specialist-agent workflow: verify creation, task transfer, child status, parent/child cancellation, budgets, authorization boundaries, recovery, and UI visibility. Preserve existing passes unless changed code or conditions require rerunning.

### 2026-11-04 continuation: delegated and specialist Agents (IDs 23–24)

- **Finding:** TaskTool delegated work synchronously and exposed temporary child status through `wait_children`, but it did not pass the active parent Run ID/session into its child Agent. `internal/run` already supported `BeginChild`, but the common CLI, chat, schedule, and server runtimes never supplied the ledger. Specialist definitions also had `Mode`, but delegated setup ignored it. Plugin agents are not resolved through TaskTool; ACP does not register TaskTool; GitHub flow has no session ledger.
- **Change:** TaskTool now receives the active parent Run/session identity. CLI run, chat, schedules, and server prompts share their run ledger with the sub-agent runtime, so delegated child Runs are created with durable parent links and final status. Plan personas can use `plan_write` for bounded Markdown and return their result directly to the parent; the session-bound `submit_plan` tool is excluded from child runs. Existing tool allowlists still narrow the registry. Build personas remain read-only because TaskTool has no per-child write approval flow; the child system prompt now states that restriction.
- **Evidence:** focused `go test` passed for TaskTool identity propagation, Agent context wiring, durable child linkage/status in temporary SQLite with a local fake provider, and persona mode/tool boundaries. Full `go test ./cmd/createcode -count=1 -timeout=600s` passed (389.352s); `go test ./internal/agent ./internal/tool -count=1` passed, with the new Agent identity regression also rerun directly. No external provider, Wails/WebView2, or Race job.
- **Limits:** parent/child cancellation follows the shared context, but child Runs are not yet surfaced in the desktop UI for inspection/recovery, and usage is not aggregated. GitHub runs are not durable child Runs; ACP currently has no TaskTool. Build-mode delegated edits need explicit approval before any safe tool-registry expansion. Browser/native acceptance remains unverified.
- **Ledger:** ID23 and ID24 remain backend `implemented`; DesktopImplementation/APIConnection/BehaviorVerification are `PARTIAL`. Totals are Desktop 31/136, API 31/136, behavior 29/136; 105 Desktop/API rows and 107 behavior rows remain open.
- **Next:** finish the P1 child/parallel workflow rows (IDs25–30) with durable lifecycle and conflict handling, then continue the remaining 136-feature, 220-operation, Home 156-adapter, and packaged Windows gates.

### 2026-11-04 continuation: parent-child Run visibility and aggregation audit (IDs 27–28)

- **Finding:** durable child Run rows existed, but parent Run detail returned only tool intents; the desktop Details panel could not show delegated task status or output. Child rows were queryable by parent ID without constraining the child session to the authorized parent's session.
- **Change:** child Runs record their prompt under the active lease. Parent Run detail includes up to 50 same-session children; prompts and responses are bounded to 4,000 Unicode characters and errors to 2,000. Child queries are ordered deterministically and filter against the parent session. The conversation Details panel now lists delegated Runs and renders their status and bounded output.
- **ID28 audit:** current `parallel.Aggregate` sorts IDs and sums status counts/token usage; `parallel --json` includes per-task outcomes, conflicts, worktrees, usage completeness, and aggregate summary. This is CLI-only: there is no desktop parallel-run action or HTTP aggregate route. Historical all-package test results were not replayed.
- **Evidence:** `go test ./internal/run ./internal/agent ./cmd/createcode -run 'TestRunDetail|TestRunLinksToParentRun|TestParallelTaskDoneGateCompletesWhenSatisfied' -count=1` passed. This includes temporary SQLite child visibility, same-session filtering, owned prompt storage, bounded response, and a local fake provider. `go test ./internal/parallel ./cmd/createcode -run 'TestAggregate|TestBuildParallelReport' -count=1` passed. Frontend `npm run check` and targeted `TodoCard.test.tsx` passed (6/6); `git diff --check` passed. No Race job, real provider, connected browser, packaged Wails, or broad test suite was run.
- **Quality boundaries:** no external provider calls or non-test task execution; the synthetic provider test requests once with `--max 1`, so no cost is inferred. Parallel scheduling above one worker and duplicate side effects were not exercised in this slice. Parent/child stop, resume, crash recovery, and token aggregation remain unverified.
- **Ledger:** IDs27 and 28 were assessed as `PARTIAL` across desktop/API/behavior dimensions; backend Status values were not changed. Counts are now Desktop 33/136, API 33/136, behavior 31/136. ID27 desktop inspection is limited to the conversation Details panel; packaged Wails and browser acceptance remain unverified.
- **Next:** inspect IDs25/26/29/30 for real parallel/sub-agent gaps, including lifecycle, dependency handling, and workspace conflict prevention. Then continue remaining 136-feature, 220-operation, Home 156-adapter, and Windows gates.

### 2026-11-04 continuation: `/parallel` temporary workspace authorization and replay

- **Finding:** the admin-only `/api/v1/parallel` route executed a task for a temporary session without checking that the API subject owned that session. The idempotency cache is keyed by route and key, and its replay path returned the cached response before the handler ran. A regression test reproduced a cross-subject admin request receiving HTTP 200 with the original owner's private task output.
- **Change:** workspace authorization now runs before idempotency lookup for `/api/v1/parallel`; when `cwd` is omitted, the request resolves the temporary workspace from `sessionID` before checking its owner. The handler also checks session/workspace authorization before execution and passes the selected session into the executor.
- **Evidence:** `TestParallelReplayRequiresTemporaryWorkspaceOwner` now covers cross-owner fresh requests and cached replays both with explicit `cwd` and with `sessionID` only. All return 403 to the foreign subject and do not increment the task execution count. Focused `cmd/createcode` tests for parallel auth/replay, DAG ordering, server capacity, temporary workspace ownership, and prompt idempotency passed (6.427s). `git diff --check` passed; Git printed only existing LF-to-CRLF working-copy notices. No Race job or external provider was used.
- **Adjacent export check:** the 2026-10-19 authorization freshness report listed `GET /api/v1/export` as an untested candidate. Current code routes non-admin export through `ExportAllForSubject`; the tracked `TestBulkExportTwoSubjectPrivacyAcceptance` exercises both API subjects, foreign-marker absence, ordinary shared sessions, pagination and admin visibility. That focused regression passed now (0.523s). Because this dirty worktree adds inline images to portable exports, `TestInlineImagesPersistExportImportAndRewind` was also run and passed (0.391s). This updates only the bulk-export evidence; it does not certify the remaining routes.
- **Resume replay cross-check:** the existing `TestTemporaryWorkspaceAPIsRequireSessionAndSubjectOwnership` fixture now stores an owner's ineligible-Run resume response and confirms a second subject reusing the same idempotency key gets 404 without the private Run marker. The focused test passed (4.856s). This is test coverage for the existing run-owner guard and pre-cache `authorizeRun`; it did not require another product-code change.
- **Limits at this checkpoint:** this closes the tested `/parallel` temporary-session path only. It is not a complete route-by-route authorization audit or packaged Windows acceptance. At that point feature IDs25/26/29/30 were unassessed and no feature ledger counts were advanced. A later 2026-11-04 continuation adds only a PARTIAL behavior entry for ID26.
- **Next:** finish Gate 1 by matching the remaining changed auth, approval, unknown-outcome, and restart-recovery paths to same-HEAD evidence. Continue without rerunning the previously broad Race jobs; then move to major UI workflows and the remaining feature/Home/Windows gates.

### 2026-11-04 continuation: temporary-session message edit authorization

- **Evidence gap:** the authorization freshness audit listed `GET/PATCH /api/v1/sessions/{id}/messages/{seq}` among guarded session routes without a direct two-subject route test. The existing `TestMessageEditEndpoint` covered ETags and owner-side edit behavior, while `sessionOwnerGuard` was already registered around this route.
- **Check:** added `TestTemporaryWorkspaceMessageEditRequiresOwner`. It confirms the owner can read the private message and obtain its ETag, a foreign subject receives 404 on read and PATCH, the rejected PATCH leaves stored content unchanged, and the owner can update with the ETag.
- **Result:** `go test ./cmd/createcode -run '^TestTemporaryWorkspaceMessageEditRequiresOwner$' -count=1 -timeout=3m` passed (package 0.428s); `git diff --check -- cmd/createcode/serve_message_edit_test.go` passed. This is test-only evidence; no production code, Race job, or external provider changed.
- **Duplicate-work check:** worktree collection authorization is already documented in `docs/archive/audit-worktree-collection-authz-20261019.md` and covered by `TestWorktreeCollectionAuthorization`. Its handlers and test are unchanged in this worktree, so that matrix was reused instead of rerun.
- **Remaining:** direct two-subject evidence for session `usage`, `workspace-association`, `verify`, `changes`, `checkpoints`, `revert`, Diff comment item/respond and session logs. This check closes only the message edit route.

### 2026-11-04 continuation: usage privacy, association ownership, and revert boundary

- **Usage finding:** the direct `/api/v1/sessions/{id}/usage` path was owner-guarded, but `GET /api/v1/usage?session=...` and non-admin aggregate usage lacked equivalent subject filtering. `TestUsageEndpointScopesTemporarySessionsToOwner` first failed as expected: each subject received the other owner's private token totals, and aggregate report included all three subjects' temporary sessions, messages and Runs.
- **Usage fix/evidence:** explicit foreign temporary-session queries now return 404. Non-admin aggregate reports include ordinary shared sessions plus only the caller's temporary sessions; admin and unauthenticated local paths retain global totals. `go test ./cmd/createcode -run '^TestUsage' -count=1 -timeout=3m`, `go test ./internal/session -count=1`, and `go test ./internal/usage -count=1` passed. No Race or provider call.
- **Association evidence:** new `TestTemporarySessionWorkspaceAssociationRequiresOwner` proves owner PUT/GET, foreign GET/PUT/DELETE 404, no private project path in foreign responses, and unchanged stored association after all denied requests. Focused test passed (0.445s package time). Handler already had `sessionOwnerGuard`; this adds route-level two-subject evidence, no product change for association.
- **Revert finding:** source review found the owner-guarded revert handler accepted a caller-supplied `cwd` without checking it against the temporary session's assigned workspace. A synthetic probe reproduced HTTP 200 and an overwrite in a different temporary directory. This is a demonstrated temporary-session workspace-boundary defect.
- **Revert fix/evidence:** temporary-session revert now uses the session's assigned root by default and rejects a different root with HTTP 409; ordinary session CWD behavior stays on its existing path. The focused regression verifies foreign subject denial (404), owner escape denial (409), no change to either file on rejection, and successful owner revert at the assigned root. `TestTemporarySessionRevertCannotEscapeAssignedWorkspace`, existing `TestCheckpointAndRevertEndpoints`, and the association test passed together (1.026s package time). The regression failed before the fix and passed afterward.
- **Remaining route evidence:** `TestTemporarySessionChangesAndCheckpointsRequireOwner` verifies owner visibility and foreign 404 for both checkpoint listings. `TestTemporarySessionDiffCommentRoutesRequireOwner` verifies owner GET/PATCH, foreign GET/PATCH/DELETE/respond denial, no private comment content, and no Run admission for a rejected response. `TestTemporaryWorkspaceAPIsRequireSessionAndSubjectOwnership` already exercises filtered and global logs; it was recently rerun for resume replay, so this work reuses that evidence.
- **Combined evidence:** `go test ./cmd/createcode -run '^(TestUsageEndpointScopesTemporarySessionsToOwner|TestTemporaryWorkspaceMessageEditRequiresOwner|TestTemporarySessionWorkspaceAssociationRequiresOwner|TestTemporarySessionRevertCannotEscapeAssignedWorkspace|TestTemporarySessionChangesAndCheckpointsRequireOwner|TestTemporarySessionDiffCommentRoutesRequireOwner|TestCheckpointAndRevertEndpoints|TestTemporaryWorkspaceAPIsRequireSessionAndSubjectOwnership|TestAdminOnlyEndpointsRequireAdmin)$' -count=1 -timeout=6m` passed (package 7.164s). `git diff --check` passed; Git emitted only LF-to-CRLF working-copy notices. No Race job or external provider.
- **Approval/recovery evidence:** `TestVerifyEndpoint` and `TestAdminOnlyEndpointsRequireAdmin` passed (package 0.862s): isolated success/failure commands in a tempdir and lower-scope rejection are covered. `TestBuildShellApprovalAllowAndDenyEndToEnd` proves deny leaves no marker and allow writes exactly once using a synthetic local fake provider. Resume safety tests reject completed/unknown/open-intent cases; `TestPromptUnknownOutcomeSurvivesHardProcessRestartWithoutReplay` verifies a simulated lost response, process kill/restart, retained `in-progress` classification, retry 409, and exactly one filesystem marker. The named resume/approval/restart group passed (package 5.468s); `go test ./internal/run -count=1 -timeout=4m` passed (5.066s); `go test ./internal/core -run '^TestDoneEvaluator' -count=1 -timeout=3m` passed (0.406s). Queue capacity/cancellation tests passed (package 1.705s). No external provider was called; the fake provider is local and synthetic.
- **Race history:** read-only Actions logs show run `41577256293` attempt 1 failed in 477s at `TestDoctorHumanOutputUnchanged` TempDir cleanup (`directory not empty`), without a `WARNING: DATA RACE` or 1200s timeout. Similar cleanup failed on `41463864313` and `41466547508`. High-confidence diagnosis is a Go telemetry sidecar racing TempDir removal; isolation via `go telemetry off` was added, then historical runs `41583902881` and master `41678722985` passed Race in 8m38s and 9m16s. The exact leftover file was not identified; `TestQueueEnqueueAcceptsPrompt` cleanup failure is a separate unresolved path. No Race job was launched in this turn.
- **Limits/next:** focused tests provide current evidence for the named safety slice, not the full 220-operation authorization/failure matrix, every project workspace contract, or packaged Wails/WebView2. Admin verify executes with OS permissions and is not a sandbox. Gate 1 stays open for remaining API/feature gaps. Continue Gate 2 primary UI workflows in the isolated Codex browser, then close remaining 136-feature, 220-operation, Home-156, and Windows gates. No real data or packaged Wails acceptance was used here.

### 2026-11-04 continuation: stale browser assets and parallel timing evidence

- **Browser diagnosis:** the already-open tab retained `index-CQzkRB8K.js`, which attempted to lazy-load the removed `HomeDashboard-CzmKjwYx.js` and got 404. A fresh request for `/` served current `index-C67v2IAB.js`; the server remained listening. This was a stale tab/bundle hash mismatch, not a server disconnect. Reload recovered the page; accessibility state and screenshot showed Home, `Server connected`, and `Live updates connected`. The only captured console error is timestamped before reload; no later error was observed. This is browser-dev evidence, not Wails/WebView2 acceptance.
- **Unknown outcome:** the synthetic `LOCAL_SLOW_RESPONSE_NETWORK_LOSS_20261104` run remains `Outcome needs review`; its detail panel shows 0 tool operations and 0 pending. It was inspected only and was not replayed or resumed.
- **Test gap found:** `TestParallelIndependentBuildsPreserveQualityAndReduceElapsedTime` logged speedup but did not require it and had no independent audit. The focused test now adds an audit command per child, asserts exactly one write tool call per child, and asserts parallel end-to-end time is lower than sequential time. Synthetic provider delay is 200ms per request to make the comparison meaningful without a Race run.
- **Result:** `go test ./cmd/createcode -run '^TestParallelIndependentBuildsPreserveQualityAndReduceElapsedTime$' -count=1 -v -timeout=4m` passed (test 5.02s, package 5.178s): sequential 2.228s, parallel 1.594s, 1.40x; max in-flight 1/2; 14 synthetic tokens per task; both independent audits passed; write tool call count 1 per child; no worktree conflicts. This proves only the two-child fixture, not full feature IDs 25/26/29/30 or actual-provider economics.
- **Adjacent focused tests:** dependency graph validation, subagent/build MCP disconnect unknown-state persistence, unknown-tool/usage fail-closed, project token budget, and child audit fail/pass/missing behavior passed (9 tests, package 4.714s) in `go test ./cmd/createcode -run '^(TestValidateSpecs|TestParallelSubagentMCPDisconnectPreservesUnknownLedgerState|TestParallelBuildMCPDisconnectPreservesUnknownRecoveryState|TestParallelUnknownToolStopsBeforeMaxToolLoop|TestParallelUnknownUsageFailsClosedWithLedgerEvidence|TestParallelUsesProjectTokenBudget|TestParallelChildAuditFailureRejectsCompletion|TestParallelChildAuditPassAcceptsCompletion|TestParallelChildWithoutAuditWarns)$' -count=1 -timeout=5m`. These use local synthetic fixtures and do not certify full UI integration or all dependency/collision/recovery paths.
- **Ledger update without duplicate runs:** the already-passing `TestCheckpointAndRevertEndpoints` plus temporary-session owner/revert route group support a partial API/behavior entry for ID39. The previously passing five-test queue capacity/cancellation group supports partial API/behavior for ID102. Re-importing the CSV confirms 136 rows, Desktop 33/136 (8 partial), API 35/136 (8 partial), behavior 35/136 (22 partial); IDs26/30/39/102 have limited behavior evidence. No backend Status column changed, and prior test groups were reused rather than repeated.
- **Conflict detector defect:** a new detached-worktree fixture with Windows-style `core.autocrlf=true` initially failed because successful Git warnings were mixed into NUL-separated filename output by `CombinedOutput`, creating a phantom conflict path. `internal/worktree.git` now returns stdout alone on success and retains both streams in error diagnostics. The regression confirms overlapping tracked `README.md` and untracked `shared.txt` are reported, unique files are excluded, and the main worktree remains unchanged. `TestDetectWorktreeConflictsReportsTrackedAndUntrackedOverlap` passed (1.327s); `go test ./internal/worktree -count=1` passed (13.521s). This gives ID30 only a partial behavior entry; the full parallel CLI flow, UI, and merge review remain unverified. No Race run.
- **Next:** run Gate 2 UI primary workflows in the connected isolated browser and separately assess parallel dependency/failure, conflict, parent/child stop-resume, and usage aggregation. Keep Gate 1, the 136 feature ledger, 220 OpenAPI operations, Home 156 product acceptance, and Windows packaging gates open until their own evidence exists.

### 2026-11-04 継続: Approval・Stop・browser bridge復帰

- `TestDesktopBrowserHarness` を分離した一時DB/workspaceで実行しPASS（322.094s）。Browser UIでAllow onceとDenyをそれぞれ操作し、許可側markerあり・拒否側markerなしをserver上のapproval stateと照合した。
- 合成Run `LOCAL_STOP_ACCEPTANCE_20261104` をUIから開始し、遅延中にStop。画面と `GET /api/v1/runs/{id}` でCancelled、detailでduration 3882ms・pending 0・tool operations 0を確認。Run historyは1件。provider callなし。
- browser-dev bridgeだけを停止した際にUIが再接続中を表示し、bridge再起動後に自動接続。同じsessionとCancelled Run履歴が保持され、再実行なし。API server process restart、Wails/WebView2、広い重複実行条件は未検証。
- 外部provider/token/cost 0、並列性未計測。Race jobは起動せず。作業後に一時API、bridge、Viteを終了し、検証用portへのHTTP接続不可を確認した。
- Next: 専用temp LOCALAPPDATAを使って未保存editor draftのbrowser reload recoveryを確認する。API server restart/no-replayと既確認のsave/conflict UIは再実行しない。

### 2026-11-04 継続: Shell応答喪失とGit取得エラー再現確認

- Shell入力応答喪失のUI追試 `TestDesktopBrowserHarness` PASS (158.366s)。隔離serverのtraceは入力request 1件、HTTP 200、idempotency recordあり、`Idempotent-Replay=false`。marker fileは1行で自動再送なし。手動確認後にShell入力を解放。`TestRunShellSmallOutput` PASS (0.254s)。
- 2026-11-04追試 `TestDesktopBrowserHarness` PASS (311.251s)。別originの隔離ブラウザーでsynthetic workspaceを開き、Shell稼働中にworkspace refreshを8回実行してUIエラーなし。API `/changes`/`/diff` の同時10組(20 request)も全件HTTP 200。
- 以前の2件のGit 500は、コード上 `RunShell` error分岐から返却されたことが分かった。一方でpath/request contextと基礎errorはログにない。`/changes`と`/diff`が候補というのは推定のまま。今回再現しなかったため挙動修正なし。再発時は隔離環境に限り、routeとredacted error stageを採取してから修正する。
- 外部provider/通常DB/ユーザーデータなし。Raceなし、API server restartを再試験せず。現在の136/220/Home-156カウンターは変更しない。次のGate 2項目はsynthetic file edit/save/conflict recovery。

### 2026-11-04 継続: ブラウザーコードエディター保存・競合解決

- 隔離synthetic workspaceの `example.go` をCodex内ブラウザーで手動編集しSave。画面のSaved表示と実ファイル内容が一致し、Git panelに `example.go Modified` が出た。
- unsaved `local-change` draftの間にfixtureを外部変更し、Saveでinline conflictを検出。UIはlocal/server両案を保持し、Keep mine後のsaveでlocal案が実ファイルに保存された。
- `TestDesktopBrowserHarness` PASS (133.722s)。browser-dev bridgeは通常のLOCALAPPDATAで起動し、isolated recovery profileではなかった。当該ファイルのsave後にclearRecoveryを呼んだが、recovery directory残存は検査していない。Wails crash recoveryの証拠にはしない。
- ID33 APIConnectionをPARTIALとして追加。現行集計: Desktop 36/136 (11 partial)、API 37/136 (10 partial)、behavior 38/136 (26 partial)。次は専用temp LOCALAPPDATAで未保存draftのbrowser reload recovery。

### 2026-11-04 browser reload後の未保存draft復旧

- Codex内ブラウザーの合成workspaceでAutosaveをOFFにし、500 ms debounce後にreload。専用temp `LOCALAPPDATA` のrecovery recordからdraftが再表示され、UIはUnsaved edits、実ファイルは元内容のまま。recovery recordは隔離profile内に1件。
- `TestDesktopBrowserHarness` PASS（209.914s）。外部provider/ユーザーDB/remote Gitなし。browser reloadは確認したが、bridge/API/Wails process restart、ACL、実アプリ受け入れは未確認。Raceなし。接続停止後に検証portはHTTP接続拒否。
- ID127の既存部分評価へ証拠を追加し、機能集計は不変。次はID126の合成workspaceにおけるfile/folder create・renameを調査・確認する。既確認のdraft/save-conflict/restart/Git経路は重ねない。

### 2026-11-04 ID126 file/folder management source audit

- Workspace.tsx file panel supports tree/list, open, and refresh; no create/rename/delete controls. `/api/v1/fs` only exposes GET/PUT. `If-Match: *` can create, but also overwrites an existing file, so it is not safe create-only behavior. No dedicated folder create or rename API exists.
- This is a source audit only. ID126 remains unassessed and does not change feature counters. Next implement safe create-file/create-folder/file-rename operations with workspace authorization, path confinement, and conflict protection, then verify in a synthetic temp workspace. Defer delete until its confirmation and recovery behavior is designed.
## 参照

- Notion進捗シート: [CreateCode 利用可能化 進捗シート](https://app.notion.com/p/1c10e12e275d44e9ba40a9d0d8ecad72)


- docs/archive/createcode-release-readiness-plan-2026-10.md — 判定基準とゲート内容。記載・証拠の時点を再確認する
- docs/release-gates.json — 現状は 2026-10-24 時点の履歴。最新候補へ再基準化する
- docs/autonomy/SURFACE_AUDIT.md — S0〜S18 の実装・API・UI・受け入れ境界
- [D6 distribution decision](https://github.com/nemuio-o/createcode/blob/6af35c16f9c925b6ff7b741d0c05432b70436e94/docs/autonomy/decisions/D6-distribution-2026-10-26.md) — origin/master 6af35c1 の配布決定
- [CLI release process](https://github.com/nemuio-o/createcode/blob/6af35c16f9c925b6ff7b741d0c05432b70436e94/docs/createcode-release-process-2026-10-26.md) — origin/master 6af35c1 の手順。Desktop 配布手順ではない

## 2026-11-04 継続確認: WorkspaceとGitのブラウザー経路

- 合成sessionのページ再読込後に会話と15件のRun履歴が表示され、ファイルツリーの既存ファイル選択で編集タブと保存済み内容が開くことを確認。ファイルは変更していない。プロセス再起動、Wails、ファイル書込・削除は未確認。
- 合成 `project-a` のGitパネルはbranch `main`、upstreamなし、ahead/behind 0/0、cleanな作業ツリー、履歴を表示し、Refresh Git statusが成功した。専用fixtureファイル1件をUIからstageし、成功表示と `Staged added` を確認。検証後にそのファイルのみunstage/削除し、UIとGit statusがcleanに戻ったことを確認した。commit/Fetch/Pull/Pushは未実施で、remote side effectはない。
- 非Git workspaceの Git status/branches/history がサーバーの情報秘匿後に汎用文言だけを返す経路を特定した。3つの `gitops` read pathを非reposentinelへ統一し、handlerは安全な固定problemを返す。GitPanelは既存の `isNotGitRepository` 判定で英語・日本語の具体的な案内を表示する。
- 確認: `TestGitReadEndpointsOnNonGitWorkspaceReturnSafeSpecificProblem` pass (cmd/createcode package 0.746s); `go test ./internal/gitops -count=1 -timeout=4m` pass (40.562s); `GitPanel.test.tsx` 6/6 pass (3.465s), including simultaneous non-repository responses; `npm run check` and `git diff --check` pass (only pre-existing LF-to-CRLF notices). Local synthetic fixtures only. Race, provider, Remote Git, and Wails remain unverified.
- Commit UI smoke then succeeded on the disposable branch `codex-git-commit-smoke-20261104`: staged one generated file, committed message `UI commit smoke 2026-11-04`, verified one-file diff and parent equal to the original `main` HEAD `f8aaf5176e36242deff5b36bec7baae8461a037a`. Returned to `main`, deleted only the verified smoke branch, and confirmed original HEAD and clean status. Commit hash `4e8d19850b30f96c9abef6130c9b5ea97dae4558` is no longer referenced. This is a local UI operation in a synthetic temp repository, not remote push or Wails acceptance.
- 136行台帳はID33/60/72/125を限定根拠付きPARTIALへ更新。集計はDesktop 36/136 (11 partial)、API 36/136 (9 partial)、behavior 38/136 (26 partial)。これらは製品全機能の受け入れではない。
- ブラウザー添付確認: `Add files or images` の実クリックで標準Windows「開く」ダイアログが出て、ファイルを選ばず閉じた。合成 `.txt` はファイル名と内容がcomposerへ展開され、合成PNGはサムネイル/Removeを表示した。選択中の非Visionモデルでは画像読取警告が出た。添付を外してcomposerが空に戻り、メッセージ送信はしていない。Wails native picker、PDF/Office抽出、provider送信は未確認。
- 既存合成履歴の読み取りではApproval拒否/許可を模したRunにそれぞれwrite error/write successが表示され、Cancelled Run 2件はtool operations 0・Pending 0。今回は履歴表示のみで承認/Stop UI操作は未実施。HomeでServer connected/Live updates connected、意図的な切断・再接続は未試験。Outcome needs review Runは再送していない。
- 当時のApproval/Stop/bridge復帰は後続節で完了し、file edit/save/conflictも後続節で確認。次は専用temp LOCALAPPDATAによるunsaved draft reload recovery。Remote Gitは実行しない。

## 2026-11-04 継続: ID126 file/folder create・rename とHome 156記録の出典

- `POST /api/v1/fs/operations` と Workspace Files panelへ、既存先を上書きしないfile/folder createとregular-file renameを追加した。workspace session owner、foreign owner拒否、path traversal、symlink parent、duplicate destination、clean editor retargetを確認。deleteは未実装。
- focused Go tests `TestFSOperationsCreateAndRenameWithoutReplacing` と `TestFSOperationsRequireTemporaryWorkspaceSessionAndOwner` pass。`npm test` 377/377、`npm run build` pass。隔離Codex内ブラウザーの合成workspaceでfolder/file作成・rename・duplicate create拒否を確認。Packaged Wailsとprocess restartは未確認。
- 同時実行した`TestDesktopBrowserHarness`は`/__smoke/complete`通知を受けず10分でtimeout。PASSとして数えず、実ブラウザーの個別操作と分離した。agent用bridge/tabを閉じ、ユーザーの19148 tabは保持。
- API test mapは221操作に一致し、新規 `POST /api/v1/fs/operations` を `VERIFIED_SUCCESS` とした。台帳ID126はDesktop/API/Behavior各PARTIAL。集計は37/136（12 partial）、38/136（11 partial）、39/136（27 partial）。
- 156/156 adapter-path実装は2026-11-03 12:54:26 JSTの `263c9cf`。実装・初期記録の作業場所はworktree `C:\src\createcode-usability-integration` とworktree固有reflogで照合済み。統合検証節の見出しはbranch `codex/usability-integration-20261103` の `4a44adb`（12:55:14 JST）で追加、PR #80 mergeは13:06:48 JST。詳細行「Adapter audit reports 156/156 paths」は同じworktreeでbranchを切替えた後の `5d1e6c1`（13:17:15 JST）で確定した。出典は `desktop/frontend/src/features/home/HOME_WIDGET_IMPLEMENTATION_STATUS.md`。`C:\src\createcode-autonomy` のW28-A checkoutは177行の旧コピーで最終節を含まず（この時点では113/156）、そこだけ検索すると見つからない。Notion P2行にも実際の作業場所と時系列を記録。
- P0 ID35「シンタックスハイライト」を部分評価済み。簡易lexerを拡張子別に接続し、専用6/6・frontend 383/383・TypeScript check・production build・隔離ブラウザーpreviewを確認。API変更なし。packaged Wails/editor acceptanceは未確認。集計はDesktop 38/136（13 partial）、API 39/136（11 partial、ID35のN/A評価を含む）、Behavior 40/136（28 partial）。次はID36「差分ビューアー」のBehaviorVerification。
- P0 ID36「差分ビューアー」を部分評価済み。単純な行文字列一致がrename元/先・空白・C-quoted pathを扱えず、ファイル単位Diffが空になる不具合を `diffUtils.ts` で修正。React UIで空白を含むrename先の差分表示、path parserのrename/quoted UTF-8/deletion/binaryを確認。workspace focused 24/24、frontend 385/385、TypeScript check、production build成功。API/backend Status変更なし。実Git APIからpackaged Wails/WebView2は未確認。集計はDesktop 39/136（14 partial）、API 39/136（11 partial）、Behavior 41/136（29 partial）。次はID36実Git/Wails差分とID37。
- adapter 156/156は製品受け入れではなく、product acceptanceは0/156。Home visual acceptance、19の端末内入力UI受け入れ、Wailsは継続。Race jobは未起動。
