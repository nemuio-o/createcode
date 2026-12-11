# CreateCode 日常利用可能化計画（2026-11-04）
## 現在位置 — 2026-11-06 04:25 JST（唯一の現行マーカー）

**Goal:** 区間5の残るP0差分10行（ID39/50/60/94/96/97/120/121/122/124）と、主要利用者経路、ID52 desktop導線を閉じる。Goalは進行中。この範囲の完了は、136機能や全Home案を含む製品全体の受け入れ完了を意味しない。

### 現在確認できた事実

- Repository `C:\src\createcode-empty-newtab-fix-20261104`, branch `fix/ui-empty-new-section-recovery-20261104`, HEAD `886cf87f50fb63a19c8bd94523b3b9da82ca1fe4`. Current expanded `git status --porcelain=v1 -uall` has 101 file paths (67 tracked modified +34 untracked), staged 0. Inventory has 187 unique rows and covers all expanded paths, no missing/duplicates. Preserve existing changes.
- 136-feature ledger: backend Statusはimplemented 134 / partial 1 / blocked-by-ui-scope 1。別欄ではDesktopImplementation 76 not assessed / 37 partial / 23 other。23件を完了扱いにせず、現行根拠を個別に照合する。
- OpenAPI operation mapは224行すべてに`VERIFIED_SUCCESS`とruntime test名がある。これは記録された成功経路の根拠であり、全操作の認証・失敗・応答喪失・副作用条件まで一律に確認した意味ではない。
- Home adapter auditは156/156記録済み。Home画面の受け入れは0/156。52種類×A/B/Cの画面・状態・スコープ・応答性・保存動作は別の未完了作業として扱う。
- `docs/autonomy/SURFACE_AUDIT.md`の最新記録ではS0–S18に製品受け入れ済みの面はなく、partial/present/open/not found。記録は履歴依存のため、変更箇所だけ現行ソースと照合する。
- **ID94/96:** existing Build allow/deny and policy tests remain reusable. New focused tests passed for pending-approval cancel classification/expiry (`internal/agent`, `internal/session`, and two Run cancel routes). `npm run check` passed. The isolated Chromium production Build E2E `node scripts/ui-e2e/run-lifecycle.mjs` exited 0 at 2026-11-06 02:46 JST; its Go `TestDesktopBrowserHarness` also exited 0 after explicit completion. It verified Allow once/Deny, pending-approval cancel ending `cancelled` with zero marker writes and expired approval, accepted decision response loss plus first status GET loss followed by explicit GET-only Verify (one decision POST total, approved state, one marker), and Always allow followed by the same-project tool call without another prompt (exactly two expected marker writes across the two tool calls). Node completion output: `...pending-approval cancellation + unknown approval response verification + persisted Always allow... E2E passed`; logs/screenshots are in `C:\Users\dev\AppData\Local\Temp\cc-run-ui-e2e-WpJQT2`, synthetic workspace only, no external provider. Two earlier E2E attempts exposed and resolved (1) Verify status losing its approval row when the approved item left the pending list; App now retains the uncertain approval record until an explicit status verification, and (2) a fake-provider fixture that did not recognize the repeat Always allow prompt; its matcher now covers both first/repeat prompts. `TestCancelWhileApprovalPendingRecordsCancelledRunWithoutUnknownOutcome`, `TestCancelRunExpiresOnlyItsPendingApprovalsAndResolvesNotices`, `TestRunCancelEndpoint`, and `TestRunCancelPendingAgentRun` passed; `node --check`, focused `git diff --check`, and `npm run check` passed. The full policy editor is a T5 non-goal; packaged Wails remains open, so broader feature acceptance remains PARTIAL.
- **ID60の今回の結果:** `TestBrowserUploadedImageSurvivesStoreReopenAndFollowUpPrompt` PASS (0.71s; cmd/createcode package 0.907s)。`TestInlineImageMigrationFromVersion15PreservesHistoryAndStoresNewUploads` PASS (0.44s; session package 0.621s)。新しいSQLite Store/serverで履歴GETが通り、新規画像bytesはStore再open後のfollow-upに使えた。v15の古い履歴はtext/refを保持するが、当時DBに保存されていない画像bytesは復元できない。
- 前回の計画・S4監査・ID94/96台帳・Notionは同期済み。今回`internal/session/approvals.go`のinventory未記載を発見し追加、expanded worktree 97/97 pathsを確認。
- 02:24 JST再開時にNotion記載のcheckoutを確認。HEADは`886cf87f50fb63a19c8bd94523b3b9da82ca1fe4`、branchは`fix/ui-empty-new-section-recovery-20261104`で一致。既存の隔離UI/APIプロセスは残っているため停止せず、新E2Eは既定の別ポート（18092/19155/15180）を使う。ユーザーの19148 tabは読み書きせず。
- 隔離Codex IABでは合成70-byte PNGの添付名chipがbrowser reload後も表示され、reload後のfollow-upが完了。画像thumbnailは表示されなかった。最終`TestDesktopBrowserHarness`はPASS (162.75s)。先行する601.09秒runは`/__smoke/complete`通知がなく失敗したためPASSに数えず、別の修正版runで確認した。外部provider、通常user DB、user-owned browser tabは使っていない。
- ID60はPARTIALのまま。実OS server process restart、packaged Wails、古いv15画像の実bytes、添付thumbnailは未確認または保存データ上復元不能。今回ID60は変更していない。
- 02:46 JST sliceではAppのuncertain approval row保持、Run cancel時のpending approval expiry、未実行intentのcancel分類、E2E fixture matcherを修正し、計画書・S4監査・feature trace/crosswalk・inventory・Notionを同期した。Crosswalk current manifest digestも、共有`serve.go`のcancel hunkを反映してID39=`cb6622813aa30cc542d4ba0999178a3b4c066669c9d3dee81510efd05e03849a`、ID97=`d6a699f3bcfb478de9045b8a488dbc8f1c578ea7460ed521bf5da41d214de692`に更新。これらのcheckpoint/path test scope外の変更なので既存focused resultsを再利用した。ユーザー所有の19148 browser tab、通常user DB、外部providerは使っていない。staged 0.
- 03:00 JSTにID124を開始。既存`TestPromptUnknownOutcomeSurvivesHardProcessRestartWithoutReplay`は別process再起動後のAPI recovery/no-replayを確認するが、現在の`run-lifecycle.mjs` RecoveryPanel経路は`bridge-stub.mjs`の合成fixtureであり、process restart後の実APIをUIで読む証拠ではない。`RecoveryPanel.test.tsx`はGET-only、遅延詳細、session open、scope filterを検証する。今回の差分はこの実欠落の接続に限定する。

### 完了した小区間 — ID39/97 current hunk受け入れ (2026-11-06 02:12 JST)

1. **入力と重複確認:** HEAD `886cf87f50fb63a19c8bd94523b3b9da82ca1fe4` のdirty worktreeを基準にし、既存ID39/97の14-file manifest・`66b8a9fc27688f2b4cec4865a1c1dc49e33fe862c75b803f9a88a70e893e44aa`記録、crosswalkと直近focused test結果を再利用候補とする。pass範囲外のcurrent hunkだけ検証する。
2. **差分範囲:** `internal/checkpoint` root identity/history/restore、およびworkspace/session ownerとalias authorizationに触れる変更に限定する。ID120の新しいrestore-upload APIテスト部分はID39/97のpath境界に必要な場合だけ含める。
3. **検証順:** `go test ./internal/checkpoint -count=1 -timeout=2m`、続いて`cmd/createcode`のretargeted junction、legacy alias、foreign owner、session-assigned root escape、cross-root revert/restore、checkpoint API testを選択して実行する。passでも他routeやWindows Wailsへ一般化しない。
4. **合格条件:** 許可rootへの要求だけ成功し、foreign/alias/re-targeted rootを拒否し、拒否前後でsource/target両rootの内容が不変。失敗なら原因を該当hunkに絞って修正し、同じfocused testsだけ再実行する。
**結果:** `go test ./internal/checkpoint -count=1 -timeout=2m` PASS (1.610s)。選択した10件のowner/alias/retarget/checkpoint API testsは`go test ./cmd/createcode -run ... -count=1 -timeout=3m` PASS (package 10.636s)。14-file ID97 current source digest `b7b45d3a2d8a58e79e42966251854b479b72636701a2fefdadc177051912a825`; 16-file ID39 current source digest `11f6911e0eccbc63f6c8d21a8b4609b135abe39aac9bfb867b89083576295332`.
5. **後続:** ID39/97 focused scope passes on current source. API denial/success/root-preservation evidence is current; browser partial-recovery evidence is separate and packaged Wails acceptance remains open. Update ID39/97 current digests/results and proceed to ID94/96. Broad Race is out of scope because no concurrency implementation changed. No real user DB, paid provider, or user-owned browser tab.
### 完了した小区間 — ID94/96 approval UI（2026-11-06 02:46 JST）

1. **現行経路の確認:** ApprovalDockのAllow once/Deny/Always allowとVerify status、App.tsxの決定POST失敗→approval GET確認→uncertain UIの経路を追う。API policy/allow-always/concurrent-winnerの既存PASSは再実行しない。
2. **既存UI証拠を再利用:** isolated production Build E2EのAllow once/Deny、通常Run cancel、same-key prompt retryをPASSとして再利用。ApprovalDock component testは重複click防止とVerify表示のDOM根拠に限定し、実ブラウザー動作とは分ける。
3. **追加シナリオ実施:** 現行fake provider/production runnerを使ったisolated browser E2Eで、(a) Always allow後の同一project後続tool callがapprovalなしで実行、(b) pending approval中のcancelでRun cancelled・markerなし・approval expired、(c) decision POST受理後の応答喪失と最初のGET失敗後、uncertain表示から明示Verify GETのみでapprovedへ収束、を追加した。
4. **検証結果:** `node scripts/ui-e2e/run-lifecycle.mjs` exit 0。Nodeは明示的な成功行を出し、Go `TestDesktopBrowserHarness`もexit 0。ログ・screenshotsは`C:\Users\dev\AppData\Local\Temp\cc-run-ui-e2e-WpJQT2`。RunCancel API tests、agent/session regression、`npm run check`、`node --check`、変更対象`git diff --check`もPASS。外部provider/user DB/user tabは未使用。
5. **原因と修正:** approval decisionが受理された直後にSSE/refreshでpending listから項目が消え、応答不明UIのVerifyボタンも消えることをE2Eで再現。`App.tsx`で不明なapproval recordを明示検証まで保持するよう修正。別のE2E失敗はfake providerがrepeat promptを認識しないfixture条件だったためmatcherを修正。キャンセル中にまだ実行されていないtool intentをunknown扱いする不具合は`internal/agent`でcancel sentinel分類を追加し、pending approvalと通知を期限切れにするRun取消処理を追加。
6. **判定と後続:** 追加UIケースはPASS。full policy editorはT5 non-goal。ID94/96のfeature全体はpackaged Wails acceptance未確認のためPARTIALのまま。次はID124 recovery panelの実process-restart経路へ進み、同じP0 slice以外を広げない。
### Goal内の残件と実行順 — 2026-11-06 04:02 JST

順番は依存関係と証拠の再利用を優先する。ID39/97 current API境界とID94/96 approval/cancel、ID50/122 setup・初回task、ID124 API hard-kill/no-replayは既存の限定PASSを再利用し、同じテスト入力や副作用を重ねない。これらの機能全体はpackaged Wails未確認のためPARTIALのまま。

1. **完了 — ID124 RecoveryPanel × 実API process restart:** process A/B PID 9608/8788、Run `run_271b8c6629cb7399`、Session `ses_a00a066b6e0307a7`。`node scripts/ui-e2e/recovery-process-restart.mjs` PASS (9.5s)。Review前prompt非表示、Review detailsとOpen session、GET-only list/detail、Run/marker各1、page errors 0を確認。証拠は一つ前の完了記録に記載。production server/packaged Wails/DPAPI/power-loss/crash cleanupは未確認でfeature全体はPARTIAL。
2. **完了（browser/API範囲） — ID120 backup/restore:** synthetic SQLiteをexport/download、file inputで選択、明示verify/confirmして別DBへrestore。bytes/hash一致、active DB不変、復元DBを別OS processで再openしてsession/messageをGET確認。APIの既存409/no-overwriteやresponse-loss UI testを再利用。Dev consoleのReact duplicate-key warningは別品質所見。feature全体はWails/native chooser等が未確認のためPARTIAL。
3. **完了（隔離browser/API範囲） — ID121 typed settings:** 合成config上で1200→1600を一度だけ保存し、If-Matchが初期ETagと一致、ETag更新、無関係行/コメント保持をAPIとファイルで確認。未保存の1700案をReloadで捨てて1600へ戻し、追加PUTなし。admin拒否・stale ETag・allowlist・secret redactionは現行hunkと同一条件の既存API testsを再利用。packaged Wailsと実ユーザー設定は未確認のためfeature全体はPARTIAL。
4. **完了（isolated Chromium/API範囲） — ID52 Shell isolationの実画面操作:** synthetic Git repoのsessionを左ナビから開き、Shell panelで利用可/admin/Windows/network-offを確認。marker-fileコマンドをAppContainerで実行し、API応答を一度失わせた後、明示確認で同じbody/keyを再送。API status/body一致、clone marker一件、原repo clean、追加read rootなし、provider requestなしを確認。Windows packaged Wailsは未確認。
5. **Windows packaged Wails統合gate:** 先行項目の不具合を直してから一度だけ実施する。ID39/97 path/owner、ID50 setup→ID122 first task→ID60 history/restart、ID94/96 approval/cancel、ID120 backup/restore、ID121 settings、ID124 recovery、ID52 Shellを合成データで通し、DPAPI・起動/接続・OS process restartも確認する。失敗した部分だけを再実行する。
6. **台帳同期と判定:** ID39/50/52/60/94/96/97/120/121/122/124のtrace、API map、crosswalk、SURFACE_AUDIT、worktree inventory、計画書とNotionを証拠に合わせる。未確認をPASSにせず、全Goal条件が満たされるまでCOMPLETEDにしない。commit/mergeは含めない。

**再利用する証拠:** ID39/97 current focused API boundary testsとisolated partial-restore browser、ID50/122 setup・初回task browser flow、ID94/96 02:46 JST approval/cancel Chromium E2E、ID124 API hard-kill/restart no-replay、ID60 Store reopen/migration/reload tests。ID60のv15履歴に当時保存されていない画像bytesは復元不能で、添付thumbnail未表示は別途UI制限として記録する。

**直近の次アクション:** Windows packaged Wails統合gateを一度実施する。最終候補artifactをビルドし、synthetic app data/DPAPI profile/API DB/isolated clone rootで起動・接続し、ID39/97 path-owner、ID50/122 setup→first task、ID60 history/restart、ID94/96 approval/cancel、ID120 backup/restore、ID121 settings、ID124 recovery、ID52 Shellを動かす。通常ユーザーデータ・実providerは使わず、failed pathだけ再実行する。Computer Useのネイティブ窓操作が使えない場合はそのgateを阻害として記録し、独立する台帳/Home/adapter差分を進める。

### 完了した小区間 — ID121 typed settings browser acceptance（2026-11-06 03:49 JST）

1. **対象・安全境界:** `scripts/ui-e2e/runtime-settings-ui.mjs`で隔離Chromium、合成SQLite、合成user config、固定synthetic tokenを使用。ブラウザーはVite→JS bridge stub→このworktreeから作った一時Go serve binary→合成APIの経路。provider refresh、実credential、実user config/DB、19148 tabは使わない。
2. **実ブラウザー結果:** Settings > Models and providersを開き、初期 `budget.tokens=1200` と `Source: User config` を確認。1600に変更して保存したPUTは1件だけで、`If-Match` は初期ETagと一致し、JSON bodyは `{"budgetTokens":1600}`。ETagは `9a90c70a…3b71b8` から `1026a27c…3361705` へ更新。独立GETは1600を返し、config fileの既存コメント、`model = synthetic-model`、`api_key_env` は保持された。
3. **再読込と重複:** unsaved 1700 draftを入力してReload settings。UIは1600へ戻り、2回目のPUTは発生しなかった。最後のdesktop request traceに `/api/v1/models/refresh` はなく、pageerrorは0。
4. **証拠と限界:** `node scripts/ui-e2e/runtime-settings-ui.mjs` PASS（7.4s）、証拠 `C:\Users\dev\AppData\Local\Temp\cc-runtime-settings-ui-ReOQEu`。成功runではfavicon 404 console error、pageerrorは0。前の試行ではReact duplicate-key warningも観測したが、今回のPASS条件とは別のconsole所見。browser→Go HTTP APIの隔離統合であり、実Wails/WebView2、native package、実user設定、OS再起動は未確認。ID121を完了扱いせずPARTIAL維持。

### 完了した小区間 — ID52 isolated Shell command browser acceptance（2026-11-06 04:02 JST）

1. **対象・隔離:** `scripts/ui-e2e/isolated-command-ui.mjs` がtemporary clean Git source、SQLite、synthetic API token、managed clone rootを作成。current worktreeからdisposable Go serve binaryをbuildし、Vite/JS bridge/Chromiumで製品App・Sidebar・Session・Shell・IsolatedCommandPanelを表示した。API availabilityはWindows/admin=true/available=true/AppContainer required/network=falseを返した。
2. **要求・再送:** Shell UIへmarker-fileコマンドを入力しKeep cloneを選択。APIで実行が完了してHTTP 200応答が返った後、Playwright routeが最初のbrowser responseだけを破棄。UIは結果unknownをsessionStorageへ保持し、明示「Check this run」操作で同じrequestを送った。POSTは2回だがIdempotency-Key/body/nameは同一。API status/bodyは初回と確認時で一致し、clone markerは `first` 1行のみ。
3. **隔離境界:** API結果で `appContainerEnforced=true`、network=false、allowReadDirs null（0件）。UIには「AppContainer enforced. Network access disabled.」「No additional read paths were granted.」と完了出力が表示された。source repoのHEADは `6ae468ee5e2deb1ae30e88090d749cf99bd5dc82` のままで `git status --short` は空、source側にmarkerなし。`/api/v1/models/refresh`要求なし。通常権限fallbackはコード経路上存在せず、unsupported OSは既存testでfail-closed。
4. **結果・制限:** `node scripts/ui-e2e/isolated-command-ui.mjs` PASS（9.4s）。session `ses_71022c6791f45ac4`、API PID 6748、証拠 `C:\Users\dev\AppData\Local\Temp\cc-isolated-shell-ui-t3aczq`。pageerror 0。React duplicate-key warnings複数と、意図的なresponse dropによるconsole `ERR_FAILED` を記録。実製品UI+Go API+AppContainerだが、Chromium/Vite/JS bridge stubのためWails/WebView2、DPAPI、native packaged app、installer起動は未確認。Goal受け入れはpartial。temp evidence内にsynthetic sourceと保持cloneを残し、既存データは変更していない。

### Goal後にも残る製品全体の棚卸し

上記Goalは限定P0群である。全製品を日常利用可能と宣言するには、DesktopImplementationの76未評価・37部分評価・23要個別確認、224 API mapの成功以外の安全境界、Home 156画面受け入れ、S0–S18各面の現行受け入れを別途閉じる必要がある。Home 156/156 adapter記録を画面受け入れと混同しない。

### 完了した小区間の計画と結果 — ID124 RecoveryPanelと実process restart（2026-11-06 03:00–03:18 JST）

**この区間の目的:** 既存の別process hard-kill/restart API検証と、現在のRecoveryPanel合成fixture E2Eをつなぎ、process再起動後に実APIが返す`interrupted_unknown` RunをHomeから確認する。送信や復旧API POSTをUIが自動実行しないこと、副作用を重ねないことを実測する。

1. **既存証拠と変更範囲を固定:** `TestPromptUnknownOutcomeSurvivesHardProcessRestartWithoutReplay`は別API processのkill/restart後のrecovery endpoint、同じprompt idempotency replay、marker 1回を証明する既存根拠として再利用する。ただしRecoveryPanelは`bridge-stub.mjs`の合成fixtureを読む既存Chromium証拠なので、process restart後の製品UI証拠とは数えない。`RecoveryPanel.test.tsx`のGET-only、詳細遅延ロード、Open session callback、scope filterも再利用し、変更しない。
2. **隔離processをUIから分離して起動:** 既存の`TestOperationProcessRestartHelperProcess`をtest helperとして使い、任意のloopback address、同一SQLite DB、同一temporary workspace、auth tokenを受け入れられるよう最小拡張する。`go test -c`で作った一時test binaryをNode E2Eが起動し、実際のhelper process PIDとready addressを確認する。ユーザー所有server/browser/DBは触らない。
3. **再現シナリオ:** process Aでsynthetic temporary sessionをAPIから作成し、async promptを1回送る。helperが副作用markerを1回書いたことを確認後、process Aを強制終了し終了状態を確認する。同じDB・workspace・addressでprocess Bを起動し、startup recovery後も同じRun ID / Session IDが`interrupted_unknown`として残り、markerが1件のままなことをAPIで確認する。
4. **RecoveryPanelを実APIへ接続:** second serverをupstreamにした別bridge/Vite pageを開き、Homeの実RecoveryPanelがunknown Runを表示することを確認する。最初は元のprompt/detailsを伏せ、Review detailsで実`GET /recovery`と`GET /runs/{id}/detail`から読み込み、Open sessionで同じsessionを開く。UI確認の間、recovery POST、prompt POST、provider/tool再実行を行わない。
5. **受け入れ条件と測定:** process A/BのPIDが異なる、二回目のserver startup logがunknown Runを1件認識、Home上のRun/Session IDとAPIの記録が一致、RecoveryPanelのnetwork traceがGETのみ、元promptは明示操作前に非表示、markerはkill後・UI確認後とも1件、Runは追加されない。画面/APIログ・screenshots・所要時間を一つのtemp evidence dirに保存する。
6. **検証順:** 新規recovery process restart E2Eを一度実行し、`TestPromptUnknownOutcomeSurvivesHardProcessRestartWithoutReplay`の不変条件も通す。変更したhelperのためfocused Go test、`node --check`、`npm run check`、対象`git diff --check`を実施する。失敗した段だけ修正し、その段を再実行する。Race、全package suite、実user data/providerは対象外。
7. **同期と次段階:** ID124 trace、S0 Recovery audit、計画、inventory、Notionに証拠と限定を反映する。API/isolated browserの合格をpackaged Wails/DPAPI/reboot受け入れへ一般化しない。Goalの次はID120/121 browser経路の不足へ進み、最後にID52製品Shell操作とpackaged Windows統合gateを残す。

**結果と範囲:** `node scripts/ui-e2e/recovery-process-restart.mjs` PASS (9.5s)。別PIDのhelper process A/Bで同一synthetic SQLite/workspaceを使い、Run `run_271b8c6629cb7399` / Session `ses_a00a066b6e0307a7` が再起動後 `interrupted_unknown` として表示された。RecoveryPanelはpromptをReview前に隠し、明示Review後に詳細GET、Open sessionでowner sessionを選択。page errors 0、recovery route traceはGET list/detailのみ、Run count=1、side-effect marker=1をUI確認後も維持。Focused hard-restart Go test PASS (1.052s)、`npm run check`、Node syntax、focused diff check PASS。証拠は `C:\Users\dev\AppData\Local\Temp\cc-recovery-restart-e2e-izM6aC`。ID124はUI/process helper経路の限定合格だが、production server binary、packaged Wails、DPAPI、power-loss/crash cleanupは未確認でfeature全体はPARTIAL。

### 完了した小区間 — ID120 backup export/verify/restore browser acceptance（2026-11-06 03:27–03:36 JST）

**目的:** ID120の既存binary backup UI/APIを、隔離した合成DBと実ブラウザーで一続きに確認する。backupはactive DBを書き換えず、選択backupは明示Verify後、明示確認を経て作業フォルダー内の新しい別DBへだけrestoreされることを証明する。実ユーザーデータやactive DBへのrestoreは行わない。

1. **重複・現行差分を確認:** `SessionManagement.tsx`, `bridge_backup.go`, `serve.go` の現在の経路と、既存React/API/bridge testsおよびID120 focused Go resultsを照合する。既存テスト入力と実装が変わっていない範囲は再実行せず、browserのfile selection/download/restore接続のみ新規確認する。crosswalk current digestは現行worktree値で、test-time SHAやPASS拡張とは扱わない。
2. **隔離環境:** 一時root配下にsynthetic SQLite server DB、workspace、auth token、restore用の未作成destinationを用意する。localhost serverとisolated Chromiumだけを使い、server working directoryの外や実ユーザーデータを指定しない。既存server processやuser-owned browser tabには触れない。
3. **ExportとVerify:** Settings > Sessions and dataで full backup downloadを開始し、保存bytesをsynthetic DB snapshotとしてSQLite integrity・SHA-256・session/message/Run sentinelを照合する。別タブ/ページ reload後にbackupをfile inputへ選び、Verifyを明示クリックし、画面digestとAPI digestが一致すること、Verifyだけではactive DB/restore destinationが変化しないことを確認する。
4. **別DB restore:** 既存しないworkspace相対destinationを入力し、確認操作前はrestore requestが出ないことを確認する。明示confirm後にrestoreし、返却SHA/bytesとファイルdigest、SQLite integrity、sentinel件数を照合する。active server DBのsentinelも前後一致させる。既存destinationへはAPI regressionで409/元bytes保持済みの根拠を再利用し、必要なら新規E2E内では既存ファイルを一時sentinelとして追加し、上書きなしだけを確認する。
5. **応答不明と安全境界:** restore POSTの応答を落とすsynthetic bridge testが既存範囲に含まれるかを先に確認する。含まれなければ、restoreが一度だけ処理された後にresponseを遮断し、UIが成功を推測したり自動POSTしたりしないことを確認する。新destinationの状態をread-onlyで調べ、再試行はユーザー操作なしに発生しない。Traversal/absolute path/live DB destinationの拒否は既存API testsを再利用する。
6. **合格条件:** browser上でdownload・file chooser selection・explicit Verify・explicit confirmationが連続して完了する。restore先だけに元のsynthetic recordが復元され、active DB・既存destinationはバイト単位で不変。SHA/integrity/件数が一致し、成功/失敗requestの回数とIdempotency-Keyが記録される。page errors 0。失敗時は再送せずGET/ファイル状態から原因を判定し、該当範囲だけ修正する。
7. **検証と同期:** 既存focused React/Go/bridge結果は関連hunk不変なら再利用。追加分に対するPlaywright/Chromium E2E、`node --check`、`npm run check`、関連Go test、`git diff --check`を局所実施し、ID120 trace/crosswalk, SURFACE_AUDIT, inventory, 計画とNotionを更新する。packaged Wails/OS restartは後段gateで確認し、本E2Eの成功をそこへ一般化しない。

**順序の根拠:** ID124の実RecoveryPanel restart表示が片付いたため、次は安全な新DB destinationを使うID120を先に閉じる。ID121はtyped configの競合検証を含むが、既存証拠の不足はUI表示/操作に限定されるためその次。ID52 Shell実操作後にWindows packaged Wails統合を一度だけ行い、最終的に台帳差分と全Goal条件を照合する。

**結果:** `node scripts/ui-e2e/backup-restore-ui.mjs` PASS (7.7s)。合成workspaceでsource server PID 6948から348,160 bytesのbackupをdownloadし、SHA-256 `4b2f262d68985d6722a86748acf34c8b960ec116d49a63e2a7f69d2781199187` を取得。実画面でファイル選択・明示Verify・明示confirm後に`restored-copy.db`へrestoreし、file size/hashが完全一致した。active DBのSession count=1とsentinel messageは前後一致。別process PID 21800で復元DBを開き、synthetic session/messageをGETで再読込した。request traceはexport GET 1、verify POST 1、restore POST 1（Idempotency-Keyあり）、pageerror 0。focused Go backup/restore tests 7件 PASS (3.058s)、`npm run check` PASS (11.862s)、Node syntax・focused diff check PASS。証拠は `C:\Users\dev\AppData\Local\Temp\cc-backup-restore-ui-36e2nK`。テストはsynthetic dataだけ。bridge transportはJS test stub経由で、実Go bridgeのHTTP streamingは既存focused bridge testsを再利用。restore response-lossはReact DOM testでのみ検証。Wails/OS restart、実native chooserは未確認。Dev browserではfavicon 404とReact duplicate-key warningを観測したが、pageerrorは0。これはID120フローの合格を変えず、別のUI品質所見として残す。

### 現在の小区間計画 — ID121 typed runtime settings browser acceptance（2026-11-06 03:37 JST）

**目的:** 既存の制限付きruntime settings editorとGET/PUT APIをsynthetic user-config file上の実ブラウザーで通し、許可された数値設定の保存・再読込を確認する。credential、接続先、通常user configは変更しない。

1. **証拠と重複範囲:** `ModelsOverview.tsx`, `api.ts`, `/api/v1/settings` handler、既存React/API testsを読み、現行hunkと既存PASSを照合する。admin denial、If-Match/古いETag、allowlist、secret redaction、environment precedence、OS file lockは現行focused testsの証明範囲が変わらなければ再利用する。
2. **隔離環境:** synthetic server DB、token、user-config YAML、loopback server、isolated Chromiumを使う。開始前後でsynthetic configを保存し、秘密値なしを確認。user-owned browser/DB/providerを使わない。
3. **画面導線:** Settings > ModelsからRuntime settings editorを開き、`budget.tokens`等の一つの許可数値を表示、編集、Saveする。UIがserver/environment overrideと再起動条件を区別している場合は表示を確認する。base_url/model/credentialは触らない。
4. **永続化:** PUTが一度だけ送られ、新ETagを受け取る。UIの成功表示後に再読込して同じ値を表示し、synthetic config file側の無関係キー・コメントが保たれることをAPI/file readで照合する。保存応答を遮断する場合はexisting testsのno-auto-retryを再利用し、値を自動再送しないことだけ確認する。
5. **拒否条件:** non-admin PUTは既存API testsから再利用。old ETag conflict後は現値を再読込し、古い内容を自動上書きしない。allowlist外キー・credential-bearing URL拒否も既存根拠を再利用する。
6. **合格条件:** browserで許可値を安全に保存・再読込でき、API PUTは1回、fresh GETは新ETag/value、configの無関係部分は不変。pageerror 0。失敗時は副作用状態をGET/read-onlyで照合し、盲目的な再POSTをしない。
7. **検証と同期:** 独立したisolated browser acceptanceと必要な関連focused testsのみ実施し、`npm run check`・`git diff --check`を確認。ID121 trace/crosswalk、inventory、SURFACE_AUDIT、計画、Notionへ証拠と残制限を更新する。packaged Wailsは後段で一回確認する。

## 履歴スナップショット — 2026-11-06 00:41 JST（次のチェックポイントで置換）

**Goal（更新後）:** 区間5の残る10 P0行（ID39/50/60/94/96/97/120/121/122/124）を、未確認範囲だけ受け入れる。setup、会話履歴、承認、backup/restore、設定、recoveryの利用者経路を仕上げ、ID52のdesktop導線も実装・検証する。状態は進行中。

- **現worktree:** `C:\src\createcode-empty-newtab-fix-20261104`、branch `fix/ui-empty-new-section-recovery-20261104`、HEAD `886cf87f50fb63a19c8bd94523b3b9da82ca1fe4`。HEADと`origin/fix/ui-empty-new-section-recovery-20261104`は一致。現在のHEAD treeは`5cab4dfed1fcdc608dbbfafa90229adbfc32f8e0`。
- **基準の区別:** 区間1で確定した履歴baseline `e6159f6` と `origin/master` `78b3cc4` はtree `823b189746192a8272305f31c8839a094a75a712` で一致。現在の未コミット差分はcheckpoint HEAD `886cf87` から測る。90 tracked +21 untrackedはe6159f6時点の履歴スナップショットで、現在値ではない。
- **現在のGit状態:** tracked modified 60、untracked files 30、staged 0、合計90 dirty paths。対象worktreeの既存変更と、C:\src\createcode の別保全untracked 4件を保持。他7件はclean。
- **inventory:** docs/archive/createcode-worktree-inventory-2026-11-05.csv は182 unique rows。現行90 dirty pathsすべてを含み、欠落0・重複0。ID52の新規UI 2 pathsを登録し、ID60の既存テストpathとID124のprocess-restart regression evidenceを更新した。未知の作業元はUnknownのまま。
- **範囲の現在値:** feature ledger 136 unique rows（backend Status: implemented 134 / partial 1 / blocked-by-ui-scope 1）。要求baselineは221 API operationsだが、current OpenAPI/mapは224（ID120 backup 2 routes + ID121 settings PUT 1 route）。Home adapter auditは156/156で既存記録を再利用し、screen acceptanceは0/156。
- **直近の差分証拠:** ID52 Shell panel consumerを追加し、availability/admin gate、no normal-privilege fallback、Idempotency-Key保存とresponse-unknown no-new-keyを実装。React component tests 6/6、npm run build PASS。ID124の新しいfocused hard-restart testはasync Runを使い、persisted unknown recoveryとside-effect no-replayを確認。GET /api/v1/isolate のworkspace固有回帰もPASS。ID60のTestSessionMessagesRemainVisibleAfterStoreCloseAndReopenはsynthetic user/assistant turnsをSQLite Store close/open後にGET APIで再読込しPASS（0.540s）。この証拠は同一OS process内のStore再openで、server process restartではない。ID52の27-file digest・ID60の5-file digestはcanonical manifest procedureでcrosswalkに記録。ID124の新しいprocess-restart testも10-file manifestに追加し、digestを再計算した。ID122はCodex IABの別タブ・synthetic API/bridge/ViteでNew sectionからfake executorへ初回タスクを1回送信。session専用private workspace配下でRunがCompleted、fake応答、Run history 1件、生成された`example.go`を確認した。
- **ID52実装と直接検証:** managed independent cloneをsource repository外に作成し、Git global/system config・template・filterの影響を抑え、`origin`/alternatesを除去する処理を `internal/worktree` に実装。`internal/isolation` はWindows AppContainerを必須にし、cloneだけ書き込み可能、明示した読み取りrootだけを追加許可、source repo/Git metadataをdeny、network capabilityなしで実行する。APIとCLIを同じ経路につなぎ、同名実行をプロセス内・Windows cross-process mutexで直列化する。再利用cloneを暗黙削除しない。clone、cleanup、read roots、認可、同じIdempotency-Keyの1回実行、CLI、AppContainer filesystem/network/child-process境界をsynthetic testで確認した。
- **ID52の残る制限:** Windows backend API/CLIとdesktop consumer/tests/buildは確認済み。Codex IAB tab 31への接続はでき、合成sessionとShell tabをread-only AX snapshotで確認したが、このsurfaceの文書化された入力APIを取得できずShell操作は未実施。別Computer Use runtime @oai/skyはkernel assets path errorで起動できない。browser/Wailsは未確認のためfeature全体はPARTIAL。未対応platformはfail-closed。
- **検証結果:** ID60のfocused SQLite Store close/open + GET API regression PASS（0.540s）。ID52のfocused Go GET availability testsとReact component tests 6/6、npm run build PASS。関連Go package suite、限定 isolation-lock Race、git diff --checkは前回PASS。ViteはHomeDashboard chunk 548.52 kBのwarningを出した。ID124はsynthetic SQLiteを使う別Go test-server processのhard-kill/restart API経路をfocused testで確認済み。packaged createcode serve、Wails、power-loss、crash-cleanupは未検証。

### 区間状態

1. **完了（履歴範囲）:** 90/21時点の全path分類、要件/証拠への対応、baseline tree確認。現在のinventoryはHEAD 886cf87基準のdirty 90件を網羅する。旧90/21を現状として再利用しない。
2. **完了（限定範囲）:** `/__smoke/complete`通知・timeout・teardown経路を記録済み。製品ブラウザー再接続とは別の受け入れとして保持する。
3. **完了（記録範囲）:** auth/owner/workspace境界、重複実行、応答喪失、approval等の既存focused証拠を再利用済み。OS隔離、Wails、未評価hunkまでPASSとはしない。
4. **完了（隔離E2E範囲）:** 同一sessionの主要操作、approval、diff、cancel、401/403/503、event resync等の既存証拠を再利用済み。packaged Wails、production-binary restart、power-loss recoveryには一般化しない。ID124の別Go test-server process restart API testは別途PASS。
5. **現在・PARTIAL:** 136 featuresとcurrent 224 operationsの台帳を維持。Goalは10 P0行と6利用者経路の差分を閉じる。ID52 backend API/CLIとdesktop Shell consumerを実装・focused test済みだがrendered-browser interaction/Wails未確認。ID39/97 current API boundary evidenceはPASSで再実行しない。ID60はuser/assistant messagesのSQLite Store close/open後のGET再読込を新規testで確認。ID94/96は12-file current digest一致、policy load・allow/deny side effect・allow-always・同時決定のfocused evidenceを再利用。ID120の現行backup/restore focused suite 6件はPASS（2.378s）。ID121はETag等の既存設定testsに加え、別Go test processが更新直前の合図後、OS lock中は500ms完了せず、解放後にだけ合成configへ書く回帰testがPASS（focused set 1.372s）。ID120/121/122/124のcurrent digestsを更新。ID124のAPI process-boundary recovery/no-replayはfocused testで確認済みだが、packaged WailsとRecoveryPanelの実process-restart表示は未確認。migrationと画像reload hydrationも未確認。

### 区間5の実施計画

1. 対象10行それぞれについて、現行hunk・関連コード・既存テスト入力/範囲を突き合わせる。コードと入力が同じ既存合格はscope限定で再利用し、変更箇所・成功拒否・副作用・応答喪失など未確認条件だけを追加検証する。
2. 依存順は認証/owner/workspace/path（ID39/97）→ setupと会話履歴（ID50/60）→ allow/deny/always・同時決定（ID94/96）→ backup/restoreと設定（ID120/121）→ first-run/recovery（ID122/124）。ID60のSQLite Store close/open後GETはfocused test PASS。ID124の別process hard-kill/restart testではpersisted agent RunがGET /api/v1/recoveryにinterrupted_unknownとして現れ、same-key retry後も副作用1回を確認。これはAPI process-boundary evidenceで、packaged UI/Wailsやpower-loss acceptanceではない。
3. ID52 desktop導線は実装済みだが、Shell panelの実操作は未確認。ID60/94/96/120/121/124の未確認範囲を進めた後、synthetic workspaceでavailability/admin gateと結果表示をComputer Useで確認する。UI経由で実行する場合も非破壊の合成コマンドに限定し、AppContainer/authorization/idempotencyの副作用境界は既存backend testsと照合する。packaged Wailsは最終統合段階で確認する。
4. UI/APIの focused checksを対象機能だけ実行し、既存コードに変更がなければ結果を再利用する。並行実行コードを変更したときだけ関連Raceを走らせる。外部providerは使わず、合成workspaceで副作用を数える。
5. 完了した各行の実測と制限を136-feature ledger、API map、crosswalkへ反映し、この唯一の現在位置とNotionを同期する。ID52はbackend・component suite・buildの証拠を記録済みだが、browser/Wails受け入れまでPARTIALを維持する。

**このGoalの完了条件:** 10行の現行差分・変更なし根拠・受け入れ証拠を区別して記録し、setup/history/approval/backup/restore/settings/recoveryの利用者経路を合成データで一度ずつ最後まで確認する。ID52 desktop導線はWindows AppContainerで動作し、失敗・重複・応答不明を安全に扱う。未確認をPASS扱いしない。

**直近完了:** ID52 Windows backendとDesktop Shell consumerのfocused tests/build、ID60 SQLite Store close/open後のsession message GET、ID39/97 current API boundary evidence、ID124の別process recovery/no-replay integration testを記録。ID94/96の12-file digest一致とapproval/policy focused testsを再利用し、T5のfull UI/TUI editor non-goalを確認。ID120 current backup/restore/export/upload focused setは6件PASS（2.378s）。ID121の4件focused config setは1.372sでPASSし、ETagを読んだ子processがparentのOS lock中は500ms完了せず、解放後に合成configへ書くことを確認した。今回ID122ではisolated Codex IABから初回taskを送信し、session固有private workspaceの作成、fake executor実行、Completed応答、Run history 1件、workspace内`example.go`を確認。関連UIテスト1/1、Go APIテスト2/2、`TestDesktopBrowserHarness` PASS（165.88s）。外部provider/user DBなし。新たな広域Raceは起動していない。

**前回チェックポイントの証拠（2026-11-06 00:02 JST）:** ID94/96の12-file current digestは `aca8d3d16a79501362a7152ab008a91badb392ab44061013703f7608250f576e` とcrosswalk記録が一致し、approval/policy focused evidenceは同一scopeのため再実行なし。ID120の6 targeted backup/restore/export/upload testsはPASS（2.378s）。ID121では `TestEditableUserSettingsCrossProcessLockSerializesWriters` を追加し、子processがETag読込後に更新直前の合図を出し、親processのOS lock中は500ms完了せず、解放後にのみ合成configを更新することを確認。4つのfocused config tests全てPASS（1.372s）。本テストはOS process restart、Wails、実user config、provider接続を検証しない。ID124 first attemptが空のrecovery listになった原因も特定: test bodyがasyncを指定せず、GET unknown対象外のkind=job queueを実行していた。async Runを使う正しいprocess-boundary testが1.030sでPASS。ID120/121/122/124 canonical current digestはそれぞれ `42f7d739a031d46574c4cdd86da6403b88ea3fc9dbb3b7149bee2237e58d8944` / `c39a78e009cdbbf44c82427a078d5edfbf343c41917530bd045359499b1dfaa3` / `ffe8755ca3b9d70b8642730e6f33495c298341545a8c43f958018b32b848b9a9` / `836c0d5ec54724dadd035b178b932d15c7901fd073106fd8c03fa76158ceec74` に更新。

**次の一手:** ID122のfirst task後private workspace materializationは隔離Codex IABで合成fake executorを使って確認済みで、同じ送信は再実行しない。次はID60の画像履歴について現行hydration/migration経路と既存テストを照合し、browser reload後の未確認範囲だけをsynthetic画像で確認する。続いてapproval/cancel、backup/restore/settings、RecoveryPanelの実API restart表示、ID52 Shell panelを対象差分だけ統合受け入れし、最後にpackaged Windows Wails/WebView2を確認する。ID50 setup suggestion staging/draft preservationは再利用し、実installは行わない。Home adapter 156/156は再実行せず、dirty worktreeを保持し、無関係な変更のstage/commit/merge/reset/cleanはしない。

### 残件一覧と実行順 — 履歴（2026-11-06 00:41 JST）

1. **ID39/97 — 認証と作業場所境界（API/browser範囲は確認済み）:** cross-workspace restore拒否・両root不変、recorded-root成功、junction retarget拒否、legacy aliased checkpoint拒否に加え、synthetic browserでpartial restoreと明示retryを確認済み。対象コード/入力に変更がない範囲は再実行しない。統合したWindows Wails受け入れだけ最後に行う。
2. **ID50/60/122 — setup・初回task・会話履歴:** ID50のsetup検出、Shellへの提案stage、draft保持、非自動実行はisolated browserで確認済み。ID122はCodex IABからNew sectionのfirst taskをsynthetic fake executorへ1回送り、Completed応答・1 Run・session専用private workspace内の`example.go`を確認済み。UI/API/harness testsもPASS。ID60はStore close/open後のtext履歴GETと同一serverでの画像follow-upを確認済み。次はID60の画像browser reload後hydrationとmigration範囲を確認し、ID122 packaged Wailsは最終gateに残す。実installは行わない。
3. **ID94/96 — permissionと承認:** current policy config/server testsとfake-provider Build allow/deny side-effect testを再利用する。確認済み範囲はallow/deny/allow-always、競合決定、policy file/environment loading。approval/cancelの統合製品経路を最終Windows受け入れで確認する。full policy-management UI/TUIはこのGoalの対象外。
4. **ID120/121 — backup/restoreと設定:** ID120のrestore/export/upload targeted tests 6件PASS（2.378s）で、別DBへのrestore、active DB保護、existing target保護、upload validationを確認。ID121はatomic/ETag/allowlist/redaction、別process lock contentionを含む4件PASS（1.372s）で、Settings browser saveも確認済み。実DBは使わず、backup選択・verify・明示confirm・別DB復元・設定保存をWindows Wails統合gateで確認する。
5. **ID122/124 — first-runとrecovery:** ID122のguide/project登録/New section遷移に加え、今回Codex IABから合成first taskを送り、private workspace materializationとfake executorのCompleted responseを確認済み。実installとpackaged Wailsは未確認で、最終gateに残す。ID124のhard-kill/restart API testはpersisted `interrupted_unknown` Run、GET recovery、same-key replay後もside-effect 1回を確認済み。DOM/bridge-stubの既存証拠は再実行せず、実API再起動後のRecoveryPanel連携とpackaged Wailsを最後に確認する。
6. **ID52 — desktop isolation operation:** Windows API/CLI、AppContainer境界、React component tests 6/6、buildは確認済み。Shell panelの実操作は未確認。次のdesktop確認ではsynthetic workspace上でavailability/admin gate、unknown result、AppContainer内の安全な完了結果を見て、source repo外への副作用がないことを照合する。通常権限へfallbackしない。
7. **統合最終gate — packaged Windows Wails/WebView2:** setup→first task→history、approval/cancel、backup/restore、settings、process restart後recovery、ID52を1回の合成データ中心の受け入れで確認する。DPAPI・起動/接続・停止/再起動を含め、既存user DB・有料providerは使わない。失敗時は症状とログを採取して対象箇所だけ再試験する。

## 目標

一般公開ではなく、ユーザーが現在のWindows環境でCreateCodeを日常作業に使える状態にする。対象は既存の136機能、OpenAPIの全操作、Homeの156案、およびS0–S18の全統合面。利用できない機能を「実装済み」と数えず、画面・API・実行・障害復旧の証拠を分けて管理する。

外部の有料providerを呼び出さない方針は維持する。ユーザーは既存ユーザーデータの利用とRaceジョブの実行を明示的に許可した。合成データを基本にしつつ、必要な受け入れでは既存データも利用できる。Raceは対象コードと仮説に合わせて実行し、以前停止した広いジョブを原因・制限時間を確認せずにそのまま再実行しない。既存のdirty worktreeは保持し、無関係な変更のstage、commit、merge、reset、cleanはしない。

## 2026-11-05 08:01 JST snapshot — 履歴（上の現行位置で置換）

確認日: 2026-11-05 08:01 JST。リポジトリは `C:\src\createcode-empty-newtab-fix-20261104`、branch `fix/ui-empty-new-section-recovery-20261104`、HEAD/checkpoint `886cf87f50fb63a19c8bd94523b3b9da82ca1fe4`。同じcommitはorigin branchへpush済み。canonical baseline treeは `823b189746192a8272305f31c8839a094a75a712` で、checkpoint前のHEAD `e6159f6` と `origin/master`（`78b3cc4`）のtreeは一致していた。checkpointは過去のdirty差分を含むためtreeはbaselineと異なる。Git statusはtracked変更25件、untracked 6件、staged 0件。baseline-to-worktree unionはtracked 136 + untracked 6 = 142 unique pathsで、inventory CSVは142 unique rowsに更新してpath集合との欠落/余分0を確認した。旧90+21のNotion記録は111件分類済みとの記録を残すが、個別path manifestはNotion/local plan/reflogから回収できず、後続snapshotとのpath単位由来は確定不能。

### 08:01 JST worktree差分の棚卸し — 履歴

- Git worktree metadataは9件。対象はbranch `fix/ui-empty-new-section-recovery-20261104` の現worktree（Git statusでtracked 25 modified + untracked 6）、同じrepoの `C:\src\createcode`（未追跡4件）、6個の既存clean worktree、および登録は残るがdirectoryが存在しないnested worktree 1件。scopeを混ぜず、他worktreeの変更は読み取り調査だけに留めた。
- `docs/archive/createcode-worktree-inventory-2026-11-05.csv` は過去checkpoint snapshot 127 pathを保持し、現baseline-to-worktree unionの142 unique paths（tracked 136 + untracked 6）へ更新した。今回照合で不足していたcrosswalk CSVとbridge regression testを追加し、path集合との欠落0・余分0、重複0。すべてのrowにworkstream・requirement mapping・origin/evidence・mapping limitあり。
- 現在のworkstream別件数はCSVを正本とする: P0 auth/lifecycle/idempotency/recovery 36; Workspace/files/Git/diff 21; agent/setup/parallel/tools 18; desktop bridge/composer/harness 18; OpenAPI/ledger/docs 15; Home 8; attachments/history 6; Settings 6; approval 4; FS operations 2; それ以外のworkstreamとinventory/evidence artifactを合計8件。
- Inventoryはpath/source/test mappingであり、全hunkの意味・挙動をレビューした証拠やfeature acceptanceではない。ID39のpreview/restore・workspace locking、区間2 harness、今回のbridge cleanup回帰とcrosswalk evidenceを区別して記録した。過去の未commit編集作者や90+21 snapshotのpath単位の由来はUnknown。
- baselineはtree object `823b189746192a8272305f31c8839a094a75a712`。`e6159f6`、`origin/master` `78b3cc4` のcommitted treesが同一であることを再確認した。旧90+21はNotionに111/111を分類したとの記録があるがpath listがなく独立再検証できない。現inventoryはbaselineから現在までのpath unionを網羅し、過去snapshotの個別path由来までは復元しない。
### 要件台帳と到達状況

| 台帳 | 現在の根拠 | 実際に分かること | まだ分からないこと |
|---|---|---|---|
| 136機能 | `docs/archive/createcode-trace-136.csv` | 136行・ID重複なし。2026-11-05 current ledger集計はDesktop: 76 Not assessed / 29 PARTIAL / 4 Not found / 27 other、API: 76 Not assessed / 25 PARTIAL / 35 other、Behavior: 74 Not run / 45 PARTIAL / 2 PASS / 15 other、Evidence blank 74。P0 48行で未評価・未実行・根拠空欄は0。ID35「シンタックスハイライト」、ID36「差分ビューアー」、ID37「差分へのコメント」は限定根拠をPARTIALで記録。ID26「並列実装」、ID30「並列衝突検出」、ID39「変更前チェックポイント」、ID102「同時実行・リソース制限」、ID33「ファイルツリー」、ID60「会話履歴の永続化」、ID72「外部資料読み込み」、ID125「ローカルGit操作」、ID126「ファイル・フォルダ管理」にも限定根拠を記録。 | 多くの機能の画面/API経路と成功・拒否・失敗挙動が未評価。ID25/29、ID26の依存失敗・UI、ID30の全CLI/UI conflict flow、Git変更操作、Wails/プロセス再起動後の履歴永続化は未確認。backend `Status=implemented` は利用可能の証拠ではない。 |
| API操作 | 現在のworktreeにある `docs/openapi.json` と `docs/autonomy/api-operation-test-map-2026-11-02.csv` | 現worktreeのOpenAPI 223操作とmap 223行が一致し、各行に少なくとも一つの記録済み成功経路がある。ID126用の `POST /api/v1/fs/operations` はfocused Go testsで成功経路を再確認した。 | committed HEAD/origin/masterのOpenAPIは219操作。223へ増えた作業ツリー差分は未コミット。223件全てを同一current worktreeで再実行した結果ではなく、認可拒否、入力境界、応答喪失、重複抑止、外部依存失敗の網羅でもない。以前の209/220/221件チェックポイントは当時の履歴値。 |
| Home 156案 | `desktop/frontend/src/features/home/HOME_WIDGET_IMPLEMENTATION_STATUS.md` | 113/156はW49-A時点の記録。その後のadapter auditは156/156、source-missing 0。完了記録は2026-11-03のPR #80統合履歴にあり、出典・所在・日付は後段の provenance 節に記録した。今回のdirty worktreeでは4幅profile（compact/medium/large/wide）の列切替と別配置保存を実装。HomeGridV4 focused JSDOM 7/7、`npm run check`、`npm run build` が成功。 | 製品受け入れは0/156。19案は現在のbackendにデータ源がなく、検証済みの端末内入力を使う。これは自動ライブ連携ではない。実画面の視認性・保存再読込・空/partial/失敗/権限不足・Windows APIは未受け入れ。 |
| S0–S18統合面 | `docs/autonomy/SURFACE_AUDIT.md` | 既知の未完了事項、各面の証拠境界、過去PASSを記録している。 | 全面の最新HEAD監査やWails受け入れではない。古い基準・過去PASSを現在の実行結果として流用しない。 |
| Windows日常利用 | Notion進捗行と隔離UI記録 | 2026-11-04にCodex内ブラウザーと開発起動Wails/WebView2でDiff表示とID37コメント保存/再試行/解決を確認。今回のWails再試行は236.48秒でPASSし、Working changes 1 fileと該当差分行を表示した。 | packaged Wails成果物での初回起動、DPAPI、ACL、Shell UI、APIプロセス停止後の実再接続・復旧は未受け入れ。過去8件のGit 500は今回再現せず、原因未確定。安全なroute/stage/exitCode記録を追加したが、原因修正とはみなさない。 |

## 完了条件（現行scope）

1. 136機能すべてに、目的のsurface、実装先、操作経路、成功条件、関連する拒否・失敗条件、現HEADの根拠がある。未実装・部分・環境依存を隠さない。
2. 現行OpenAPI全224操作（要求baseline 221 + ID120の2 routes + ID121の1 route）の登録・実行根拠がcurrent HEADと一致する。主要な認可/作業場所境界、競合、重複、応答喪失、復旧の分岐は成功経路と別に検証される。
3. Home 156案すべてが選択可能なデータ経路を持ち、画面上の保存・再読込・レスポンシブ表示・状態表示を受け入れる。手入力が必要な19案は手入力であることと制約を画面に明示する。
4. 主要な利用操作を、接続、作業場所選択、会話の複数ターン、ファイル/画像添付、承認、実行結果/差分、停止・再開、切断後復旧まで同じ製品UIで完了できる。
5. 認証と作業フォルダ境界が他ユーザー/他sessionへのアクセスや副作用を防ぐ。タイムアウト/不明な結果を無条件で再送せず、再起動復旧でRun/Approval/intentの実状態を確認できる。
6. Packaged Windows Wails/WebView2で起動、接続、主要操作、DPAPI保護、強制終了・再起動復旧を確認する。Codex内ブラウザーのDOM確認はこの代替にしない。
7. 証拠は同一HEAD、実行コマンド、実測時間、テスト対象データ、provider、重複実行/復旧結果を結びつける。費用・tokens・並列数は測定していない場合「未測定」とする。

## Original gate plan — historical (superseded by the current 9-stage marker above)

### Gate 0 — 台帳と変更範囲を固定（path inventory完了、hunk/crosswalk継続中）

- `openapi.json`、223操作表、136機能表、156 Home adapter表の件数・識別子・状態を機械的に突合する。
- 古い209件、113/156などの履歴値と、後続状態・製品受け入れを区別する。
- dirty worktree各変更を現在の受け入れ行と関連づけ、過去PASSは関連コード/依存/条件が不変な範囲だけ再利用する。
- 終了条件: 台帳の分母、現行の未完了項目、次に検証する1項目が一致している。

### Gate 1 — 認証・境界・重複・復旧・承認（P0、進行中）

- owner/session認証、workspace exact-root/path traversal、API routeごとの認可と書き込み先を確認する。
- 同一操作の二重送信、冪等キーの有効期間、応答喪失後の「実行済み/不明」分類、queue飽和、同時実行を確認する。
- Shell/Git/ファイル書き込みの承認、拒否後の無副作用、Stop/Resume/再起動復旧を確認する。
- 不明な副作用は証跡なしに自動再送しない。並列/Race機能を動かす前に、通常の非Race隔離試験で衝突条件と重複結果を特定する。必要なら原因が明確になった該当テストだけをRace実行し、過去に停止した広いジョブはそのまま再実行しない。
- 終了条件: 各境界の成功/拒否/応答喪失/再接続試験が揃い、他sessionにデータ・副作用が漏れず、一度だけ実行されるか安全にunknownとなる。

### Gate 2 — 主要操作の端から端まで（P1）

- Codex内ブラウザーの接続済み隔離環境で、Home/Workspace/Section、添付、複数ターン、Approval、Shell、Git/Diff、通知、切断・再接続を操作する。
- AI呼び出しが必要な経路はローカル合成providerに限定し、stub-onlyのReact確認と実server接続を区別する。
- 子Run、parallel taskの依存/失敗伝播、worktree衝突、親子stop/resume/recovery、親子利用量の集計を監査する（136機能ID25/26/29/30）。
- 終了条件: 主要操作を画面から完了でき、失敗表示と復旧が実状態に一致する。Run/intent/provider呼出しの重複数と経過時間を記録する。

### Gate 3 — 136機能を全件照合（P1/P2）

- CSVの1行ごとにDesktop/API/behaviorの到達先と根拠を埋める。backend Status列は別評価として保持する。
- 既存テスト、API map、設計書を照合し、実装欠落は小さな回帰テストと限定変更で埋める。
- 終了条件: 未評価行が0。部分機能は制約を明示し、要件の許容範囲か実装不足かを決定記録に残す。

### Gate 4 — Home 156案を実画面受け入れ（P1/P2）

- 156案を画面サイズ/密度の組ごとに分割し、保存・再読込・移動・サイズ変更、loading/empty/partial/error/unauthorizedを記録する。
- 最大表示数での通信並列性、応答性、memory、localStorage、ドラッグ/resize競合を計測する。
- 端末内入力19案は入力・validation・永続化を確認し、自動データ接続と誤認させない。
- 終了条件: 実画面受け入れ156/156。adapter test passだけでは製品受け入れに数えない。

### Gate 5 — Packaged Windows運用（P0/P2）

- 隔離Windows環境でpackage/build/install/first launch/server connectを行う。
- 作業場所選択、添付、Shell/Git/承認、WebView更新、DPAPI保存、ACL、強制終了と再起動後のdraft/Run/Approval復旧を試す。
- 終了条件: 利用者手順が現物で再現し、制約・バックアップ・復旧手順が記録される。

### Gate 6 — 統合判定

- 各台帳、UI受け入れ、OpenAPI、security/recovery、Windows記録を同じコミット候補に結び直す。
- 変更ファイルに関連するテストのみ実行し、未変更領域の古い合格はそのまま根拠にしない。
- 完了レポートは品質、重複実行、費用/tokens、経過時間、並列性、復旧、ブラウザー/Wailsの証拠を別々に示す。

## 初期の直近の次作業 — 履歴（現行位置で置換）

2026-11-04のGate 1確認で `/api/v1/parallel` の一時workspace owner認可漏れを発見し、冪等応答の再生前に所有者判定する修正を追加した。修正前は別subjectのadmin tokenで同じ冪等キーを再送すると、他ownerのtask出力がHTTP 200で返ることを回帰テストで再現した。修正後は明示 `cwd` と `sessionID` のみの両経路で、別ownerの新規実行・cached response replayが403となり、副作用回数が増えないことを確認した。focused `cmd/createcode` tests 6件が6.427秒で成功し、`git diff --check` も成功（既存worktreeのLF/CRLF変換警告のみ）。Race job・外部providerは使っていない。

既存の `docs/archive/audit-authz-evidence-freshness-20261019.md` が挙げた一括export候補も現ソースで照合した。非adminは `ExportAllForSubject` を通り、tracked `TestBulkExportTwoSubjectPrivacyAcceptance` はsubject別の全ページ/limit=1、foreign marker、ordinary shared session、admin controlを確認する。今回これを1回実行して成功（0.523秒）。export内容にinline imageを加えたdirty変更があるため、別途 `TestInlineImagesPersistExportImportAndRewind` も成功（0.391秒）。この2件で一括export経路の証拠は更新したが、他route全件の認可完了とはしない。

Resumeの認可前キャッシュ再生も既存の二者fixtureに1ケース追加した。ownerの未適格Runに対する拒否応答を保存した後、別subjectが同じキーを再生すると404となり、private Run markerが返らない。`TestTemporaryWorkspaceAPIsRequireSessionAndSubjectOwnership` は追加後4.856秒で成功。これは既存の `/runs/{id}` owner guard/pre-cache `authorizeRun` の証拠で、新しいproduct code変更ではない。

過去の認可証拠ギャップ表にあるsession subrouteのうち、`GET/PATCH /api/v1/sessions/{id}/messages/{seq}` を今回限定して補った。追加した `TestTemporaryWorkspaceMessageEditRequiresOwner` はownerのGET/ETagとPATCHを許可し、foreign subjectのGET/PATCHを404にし、拒否後も保存内容が変わらないことを確認する。`go test ./cmd/createcode -run '^TestTemporaryWorkspaceMessageEditRequiresOwner$' -count=1 -timeout=3m` は成功（package 0.428秒）、対象ファイルの `git diff --check` も成功。これは認可routeの直接証拠であり、プロダクトコード変更ではない。隣接するworktree list/createの二者認可は `docs/archive/audit-worktree-collection-authz-20261019.md` と `TestWorktreeCollectionAuthorization` が既にあり、当該handler/testがこの作業で変わっていないので再実行しなかった。

2026-11-04にGate 1のroute確認を継続した。`GET /api/v1/usage?session=` と集計usageの二者試験を追加し、修正前にforeign temporary sessionのtoken totalsが返ること、global reportが全subjectの totals/countsを含むことを合成fixtureで再現した。非adminのsubject別usage集計とsession countを分離し、foreign session指定を404にする修正後、`TestUsageEndpointScopesTemporarySessionsToOwner`、既存usage tests、`internal/session`、`internal/usage` のfocused testsが成功した。従来のowner guard確認だけではglobal usage漏えいを検出できなかったため、認証と集計範囲を別々に扱う。

workspace-associationには `TestTemporarySessionWorkspaceAssociationRequiresOwner` を追加した。ownerは関連付けでき、foreign subjectのGET/PUT/DELETEは404となり、拒否後に関連付けが不変であることを確認した。`/revert` ではソース確認後に合成workspace外の復元を試し、修正前にHTTP 200で別の一時ディレクトリのファイルを上書きすることを再現した。修正では一時sessionの復元先をsessionの割当rootに限定し、body/queryのrootが異なる場合は409、root省略時はsession.CWDを使う。foreign subjectは404で副作用なし。`TestTemporarySessionRevertCannotEscapeAssignedWorkspace` と既存 `TestCheckpointAndRevertEndpoints` は修正後成功。一般sessionの既存body CWD動作は維持した。

message editのowner/foreign試験は成功済み。worktree list/create認可は既存 `docs/archive/audit-worktree-collection-authz-20261019.md` と変更されていない `TestWorktreeCollectionAuthorization` を再利用した。新しいusage・association・revert回帰テストは合成subject/session/workspaceのみを使い、Race、外部provider、実ユーザーデータは使っていない。usageおよびrevertの修正前失敗は脆弱性を確認するための意図的なnegative probeであり、修正後のpassと区別して記録する。

追加した `TestTemporarySessionChangesAndCheckpointsRequireOwner` はownerにcheckpoint pathを返し、foreign subjectの `changes` と `checkpoints` は404で情報を返さないことを確認する。Diff comment itemのGET/PATCH/DELETEとrespondも `TestTemporarySessionDiffCommentRoutesRequireOwner` で確認し、foreignは404、private comment本文を返さず、Runを作成しない。ownerのGET/PATCHは成功する。session logsのsubject filterとrun/job visibilityは、既存 `TestTemporaryWorkspaceAPIsRequireSessionAndSubjectOwnership` が直近のresume replay検証でも実行されているため再利用した。

現在、session subrouteではusage、workspace-association、message edit、changes/checkpoints、revert、Diff comment item/respond、logsに直接の二者認可根拠がある。verifyはadmin-only gateとsuccess/failureを確認したが、admin commandはOS sandboxではない。Run再開、approval拒否、unknown outcome、process restart後のno-replay、queue容量も今回または直近のfocused evidenceで確認した。これは221操作全体やGate 1全体の完了を意味しない。136台帳のID25/29は未評価。ID26とID30は後段の限定fixtureをPARTIALとして追加したが、機能全体の完了には数えない。

追加確認: `TestVerifyEndpoint` は成功・失敗commandを隔離tempdirで確認し、`TestAdminOnlyEndpointsRequireAdmin` は低権限write tokenでのverify拒否を確認する。adminが指定できるverify CWDはOS sandboxではなく、CLI全権限を持つadmin操作として扱う。`TestBuildShellApprovalAllowAndDenyEndToEnd` はfake providerで、拒否時にmarker fileが作られず、許可時は1回だけ作成されることを確認する。`go test ./cmd/createcode -run '^(TestRunResumeContinuesAfterTurnLimit|TestRunResumeRejectsCompletedGoal|TestRunResumeRejectsUnsafeRuns|TestBuildShellApprovalAllowAndDenyEndToEnd|TestCreateSessionAndFirstPromptOperationStatusSurviveStoreRestart|TestPromptUnknownOutcomeSurvivesHardProcessRestartWithoutReplay)$' -count=1 -timeout=8m` がpackage 5.468秒、`go test ./internal/run -count=1 -timeout=4m` が5.066秒、`go test ./internal/core -run '^TestDoneEvaluator' -count=1 -timeout=3m` が0.406秒で成功。硬いprocess restart試験は応答喪失を作り、保存済みoperation outcomeを復元し、未確定promptの再実行を409で拒否しmarker side effectが一度のままであることを確認する。queue容量/キャンセル試験5件はpackage 1.705秒で成功。

Race履歴はGitHub Actionsのread-only記録で再確認済み: `41577256293` attempt 1 は1200秒停止でも `WARNING: DATA RACE` でもなく、`TestDoctorHumanOutputUnchanged` のTempDir cleanup `directory not empty` で失敗した。同テストで再発し、isolated HOME/XDGの `go telemetry off` が追加された後、`41583902881` とmaster `41678722985` のRace workflowはそれぞれ8:38/9:16で成功。Telemetry sidecarとの競合は高確度診断だが、個別残存ファイルはrunnerから特定されていない。別経路 `TestQueueEnqueueAcceptsPrompt` cleanup失敗は未解決。今回Raceは起動せず、関連通常テストだけを実行した。

Gate 1は主要な認証/owner boundary、承認、冪等/resume、unknown outcome、process restart、queue容量の限定証拠を得たが、221 API操作すべての拒否/失敗表と全作業場所契約は未完了なので継続中とする。次はこの安全ログを反映し、Gate 2のCodex内ブラウザー隔離環境で接続、workspace選択、複数ターン、添付、Approval、Shell、Git/Diff、Stop、切断/再接続を同一セッションで通す。未実施のUI経路は製品受け入れ済みに数えない。そこから136 feature/221 API/Home 156の差分を1機能群ずつ埋め、最後にpackaged Wails/WebView2で受け入れる。

Race停止調査の記録は [リリースロードマップ](createcode-release-roadmap-2026-10.md) の2026-11-04 Race履歴節を参照する。そこで確認した過去の停止・失敗原因が解消した根拠なしに、広いRace jobを起動しない。

### 2026-11-04 継続: ブラウザー再接続と並列品質・時間

- Codex内ブラウザーの旧タブは `index-CQzkRB8K.js` を保持したまま、distから消えた `HomeDashboard-CzmKjwYx.js` をlazy importして404になっていた。新しい `/` は `index-C67v2IAB.js` を返していたためserver listener自体の切断ではなく、旧タブと置換済みfrontend assetsのhash不一致が原因。reload後、Home描画、Server connected、Live updates connectedを確認。consoleに残る唯一のerrorはreload前の古いtimestampの404で、reload後のエラーは確認されていない。
- 既存の `LOCAL_SLOW_RESPONSE_NETWORK_LOSS_20261104` 合成RunはRun detailsでtool operations 0、Pending 0、Outcome needs review。結果不明のケースなので再送・resumeはしていない。
- `TestParallelIndependentBuildsPreserveQualityAndReduceElapsedTime` は以前、名称と異なり所要時間短縮をassertせず、audit commandも未指定だった。合成providerの待ち時間を200msにして `parallelElapsed < sequentialElapsed` を判定し、各タスクのwrite tool callが一度、独立auditがpassすることを確認するようにした。
- 更新後の `go test ./cmd/createcode -run '^TestParallelIndependentBuildsPreserveQualityAndReduceElapsedTime$' -count=1 -v -timeout=4m` は成功（test 5.02s、package 5.178s）。sequential 2.228s、parallel 1.594s、1.40x、max in-flight 1/2、14 synthetic tokens/task、各タスクwrite tool call 1回、independent audit pass、conflict 0。実費用は適用外の合成provider値。これは2タスクの限定fixtureであり、ID25/26/29/30全体の評価やRace evidenceには数えない。
- 依存graph validation、MCP切断時のunknown state保存、unknown tool/usage fail-closed、project token budget、child audit成功/失敗/warnのfocused 9 testsも合成serverで成功（`go test ./cmd/createcode -run '^(TestValidateSpecs|TestParallelSubagentMCPDisconnectPreservesUnknownLedgerState|TestParallelBuildMCPDisconnectPreservesUnknownRecoveryState|TestParallelUnknownToolStopsBeforeMaxToolLoop|TestParallelUnknownUsageFailsClosedWithLedgerEvidence|TestParallelUsesProjectTokenBudget|TestParallelChildAuditFailureRejectsCompletion|TestParallelChildAuditPassAcceptsCompletion|TestParallelChildWithoutAuditWarns)$' -count=1 -timeout=5m`、package 4.714s）。これはユニット/統合fixtureの根拠で、実server UI workflow、競合全行、親子stop/resume全体を受け入れたものではない。
- ID30の衝突検出は新しい合成Git testで再現した。Windowsの `core.autocrlf=true` が出すGit warningが `internal/worktree.git` の `CombinedOutput` 経由でstatus/diffのNUL区切り標準出力に混ざり、衝突一覧に架空のパスとして現れた。成功時はstdoutだけ返し、失敗時だけstdout/stderrを診断に含めるよう修正した。`TestDetectWorktreeConflictsReportsTrackedAndUntrackedOverlap` はtracked `README.md` とuntracked `shared.txt` を衝突として返し、unique filesを無視し、元worktreeのREADMEが不変なことを確認。修正後focused testは1.327s、`go test ./internal/worktree -count=1` は13.521sで成功。Raceなし。
- 136台帳は同一worktreeで実行済みの証拠を再利用し、`Import-Csv`で行数と状態を再集計した。Desktop 33/136 (8 partial)、API 35/136 (8 partial)、挙動35/136 (22 partial)。ID30 conflict helper、ID39 checkpoint/revert、ID102 queue capacityは直近のfocused test結果に基づきPARTIALに更新し、同じテストを重ねて走らせていない。
- 次のGate 2作業はブラウザーの主要経路を同じ隔離環境で通すこと。並列の依存失敗・衝突・親子stop/resume/usageと136台帳ID25/26/29/30も継続対象。Wails/WebView2は別の未受け入れゲート。

### 2026-11-04 継続: ファイルツリー・履歴・Gitパネル

- 合成一時workspaceのファイルツリーで `local-approval-allow.txt` を選択すると編集タブが開き、保存済み文字列 `LOCAL_APPROVAL_ALLOWED` が表示された。ファイルは変更していない。これはブラウザーUIの限定確認で、ファイル作成・保存・削除、権限失敗、Wailsは未確認。会話・実行履歴は同じ合成sessionをページ再読込した後も表示されたが、プロセス再起動やWails永続化の証明ではない。
- 別の合成Git workspace `project-a` ではGitパネルにbranch `main`、upstreamなし、ahead/behind 0/0、clean、履歴を表示し、Refresh Git status後も状態を取得できた。専用テストファイル1件を新規作成してUIからstageし、`Operation completed` / `Staged added` を確認。検証後にそのファイルのみunstage・削除し、UIとGit statusの両方でcleanを確認。commit、Fetch/Pull/Pushは実行せず、remote設定も変更していない。
- 先に見つかった非Git workspaceの汎用エラーをコードまで追跡した。`gitops.Status` だけでなくbranches/historyも通常のエラーに落ち、GitPanelの並列リクエストで詳細伏せ後のgeneric errorが競合し得た。3経路を `ErrNotRepository` に統一し、APIはパスやstderrを含まない固定title/detailを返し、GitPanelは専用案内を英語/日本語で表示するよう修正した。
- 回帰確認: `TestGitReadEndpointsOnNonGitWorkspaceReturnSafeSpecificProblem` 成功（cmd/createcode package 0.746s）、`go test ./internal/gitops -count=1 -timeout=4m` 成功（package 40.562s）、`npx tsx --test src/features/workspace/GitPanel.test.tsx` 6/6成功（3.465s）、`npm run check` と `git diff --check` 成功。最初のReactテスト失敗はfixtureがHTTP 400を包むbridge envelopeを誤ってHTTP 200として構成していたもので、fixture修正後は成功。Git diff checkの出力は既存worktreeのLF→CRLF変換警告のみ。実provider、remote Git操作、Race、Wailsはなし。
- 台帳ID33/60/72/125は画面で見えた範囲に限りPARTIALへ更新。現在はDesktop 36/136（11 partial）、API 36/136（9 partial）、挙動38/136（26 partial）。同じ検証を重複実行せず、パッケージ版や変更系操作の未検証を残す。
- 合成Git fixtureのcommit確認も完了。専用branchで新規1ファイルをUIからstageし、メッセージ `UI commit smoke 2026-11-04` でcommit `4e8d1985` を作成。親は初期 `main` の `f8aaf5176e36242deff5b36bec7baae8461a037a`、変更ファイルは専用fixture1件だけ。mainへ戻し、テストbranchを削除し、main HEAD・working treeが初期状態のままなのを確認した。remote操作はなし。
### 2026-11-04 継続: 添付・承認・停止のブラウザー観察

- 同じ隔離合成sessionで `Add files or images` を画面からクリックすると標準Windowsの「開く」ファイルダイアログが開いた。Escapeで閉じ、この確認ではファイルを選んでいない。別のfile-input確認では合成 `.txt` のファイル名と内容が `### Included` ブロックとしてcomposerに挿入され、合成PNGはサムネイルとRemove操作を表示し、選択中の非Visionモデルでは画像を読めない警告が出た。PNGをcomposerから外し、composerが空で送信無効に戻ることを確認した。どちらも送信していない。これはCodex内ブラウザーのfile-input/Windows dialog経路で、WailsのpickerやPDF/Office抽出の受け入れではない。
- 既存の合成Run履歴を読み取り専用で確認した。承認拒否を模したRunはCompleted/1 write error、許可を模したRunはCompleted/1 write success、2件のCancelled Runはtool operations 0・Pending 0だった。これは既存結果の表示で、今回ブラウザー上でApproval操作やStopを実行した証拠ではない。`Outcome needs review` のネットワーク喪失Runは再送・Resumeしていない。
- Homeへ戻った後も `Server connected` と `Live updates: Connected` を確認した。以前のstale asset reload後の接続回復と現在接続中の表示は確認済みだが、現在のserverを止める危険を避け、意図的な切断・再接続は試していない。
- ID72はテキスト/画像添付とWindows「開く」ダイアログのブラウザー操作を含む限定根拠としてPARTIALのまま更新。behaviourの部分評価は26件。PDF/Office読取、実provider送信、Wails、添付後の複数ターン・再読込・session分離は未確認。生成した67-byteの合成PNGはTempのテスト用uploadsフォルダーに残っている（アプリ上の添付はRemove済み）。
- 当時の次作業（Approval許可/拒否、Stop、隔離再接続）は後続節で完了し、ファイル編集・保存・競合復旧は「エディター保存と外部変更競合」節で確認済み。次は隔離したLOCALAPPDATAで未保存draftのreload復旧を確認する。

## 2026-11-04 継続: 隔離ブラウザーの承認・停止・接続復帰

- `CREATECODE_UI_SMOKE=1` の `TestDesktopBrowserHarness` を一度起動し、実際のCodex内ブラウザー操作を含めて成功（package 322.094s）。DB・workspace・API serverはテスト一時領域、executorは決定的なローカルfixture。外部providerと通常ユーザーDBには接続していない。
- Approval許可: UIの「Allow once」を押すとapprovalはapproved、executionFinished=true、一時markerあり。拒否: UIの「Deny」でdenied、executionFinished=true、拒否側markerなし。UI操作と保存状態が一致した。
- Stop: 合成promptを送って遅延中に「Stop current run」を押した。UIはCancelled、Run IDは `run_4281511d0f080220`。API detailもcancelled、duration 3882ms、pending 0、intentsなし、tool operationsなし。Run historyは1件で、復旧後の再送・再実行もなかった。
- 復旧: Vite画面と一時API serverを維持してbrowser-dev bridgeだけを停止すると、画面に「Reconnecting to your server / Desktop connection unavailable」が出た。同じbridgeを再起動後、自動でServer connectedに戻り、同じsessionとCancelled Run履歴が残った。確認したのはbrowser-dev bridge断・復帰で、API serverプロセス再起動やpackaged Wailsの復旧ではない。
- 品質: 外部provider要求/token/costは0。並列性はこのsliceで未計測。停止は1個のsynthetic Runに限る。許可fixtureのmarkerは存在確認であり、同一commandの重複回数を測る計測ではない。Race jobは起動していない。Gate 1/2全体やP1進捗行はPartial/In progressのまま。
- 次: browser-dev bridgeのLOCALAPPDATAを専用temp profileへ隔離し、未保存editor draftのブラウザーreload後の復旧を確認する。API server process restart/no-replayと既確認のsave/conflict UIは重ねて実行しない。

## 2026-11-04 継続: Shell入力の応答喪失・Git取得エラー再現確認

- Shell unknown delivery: `TestDesktopBrowserHarness` PASS (158.366s)。合成入力のHTTP応答だけを落とすと、UIは入力を保留して手動確認を要求した。traceはHTTP 200、idempotency recordあり、`Idempotent-Replay=false` の要求1件。markerファイルは1行だけで、自動再送なし。手動確認後に入力が再開し、`TestRunShellSmallOutput` もPASS (0.254s)。
- 今回の追試: `TestDesktopBrowserHarness` PASS (311.251s)。server-owned Shellを起動した状態でUIからworkspace refreshを8回行い、目視上のエラーはなし。synthetic APIに `/changes` と `/diff` を10組並列送信し、20件すべてHTTP 200。provider/通常DB/ユーザーworkspace不使用。
- 以前の2件の `git failed` / `the git command could not run` はソース上 `finishWorkspaceGitRequest` の `RunShell` error分岐から返ったことまで確定。失敗したrouteと基礎OS errorは記録されない。`App.tsx` が `/changes` と `/diff` を並列取得するため候補経路だが、これは未確認の推定。今回は再現せず、プロダクト挙動の修正はしていない。
- 再発時は隔離fixtureでrouteと機微情報を含まないerror stageを記録してから修正仮説を立てる。絶対パスやcommand outputは記録しない。process restart/no-replayの再試験、Race jobは不要/未実施。Gate 2のファイル編集・保存・conflict recoveryは後続節で確認済み。次は専用temp LOCALAPPDATAでunsaved draft reload recovery。
- token/provider cost 0、Raceなし、未測定tokenなし。現行台帳の分母・状態は変えていない。

## 2026-11-04 継続: エディター保存と外部変更競合

- 隔離API server/workspaceとCodex内ブラウザーで、Autosave offの `example.go` を手動編集・保存。UIは `Saved` を表示し、実ファイルを読むと `browser-ui-saved` が保存されていた。Gitパネルでも `example.go Modified` を確認。
- その後、未保存のlocal draft `local-change` を持つ間に同じ行を外部で `server-change` に変更し、画面からSave。ETag付きsave前の再読込でinline conflictを表示し、local draftとserver versionの双方を保持した。「Keep mine」で解決し、再度SaveするとUI `Saved`、実ファイルは `local-change` になった。ID33 API/UI証拠をPARTIALとして追加。ID127のbehavior evidenceを更新。API evaluatedは37/136 (10 partial)、Desktop 36/136 (11 partial)、behavior 38/136 (26 partial)。backend Status列は変更していない。
- `TestDesktopBrowserHarness` PASS (133.722s)。provider/通常API DB/workspaceなし。ただしbrowser-dev bridgeはLOCALAPPDATAを専用tempへ隔離していなかった。保存成功時は当該ファイルの `clearRecovery` を実行したが、Recovery領域の残存状態は調べていない。他のユーザーdraftには触れていない。DPAPI crash/reload recoveryやWails WebViewの受け入れには数えない。
- 保存の重複回数は計測していない。external provider/token/cost 0、Raceなし、API server restartや既確認Git conflict試験は未再実行。次は専用temp LOCALAPPDATAで未保存draftをbrowser reload後に復旧する。

## 2026-11-04 継続: 隔離ブラウザーの未保存draft再読込復旧

- browser-dev bridgeの `LOCALAPPDATA` をこの検証専用の一時profileへ隔離し、AutosaveをOFFにして合成workspaceの `example.go` を編集。500 ms debounceより長い900 ms待機後にブラウザーを再読込した。
- 再読込後、エディターに未保存draft `recovery-after-reload` が復元され、UIは `Unsaved edits` を表示。workspace上の実ファイルは元の `return "original"` のまま。隔離profileの `CreateCode/Recovery` にはopaqueな`.draft` recordが1件存在した。通常のLOCALAPPDATAや他のdraftは読み書きしていない。
- `TestDesktopBrowserHarness` PASS（test 209.76s / package 209.914s）。外部provider・ユーザーAPI DB/workspace・remote Gitなし。今回確認したのはbrowser reload後の復旧で、API/bridge/Wailsのプロセス再起動、ACL検査、競合draft、重複要求数は未評価。Race jobも未実施。API・Desktop・behaviorの集計は既存ID127の部分評価内なので増加なし（36/136、37/136、38/136）。
- 作業後に検証bridge/Viteを停止し、Codex内ブラウザーの検証tabを閉じた。各検証portへのHTTP接続は拒否された。netstatにはPID 0のplaceholderが表示されたが、テストserver processとして解決できなかった。
- 当時の次作業は台帳ID126「ファイル・フォルダ管理操作」だった。実装・限定評価は本計画末尾の2026-11-04追記で完了記録した。削除、packaged Wails、プロセス再起動後の受け入れは引き続き未対応。
## 2026-11-04 source audit: 台帳ID126 ファイル・フォルダ管理操作

- `Workspace.tsx` のFiles panelはtree表示、folder展開、fileを開く、path指定で開く、refreshだけを実装している。file/folder create、rename、deleteのUI操作はない。
- `/api/v1/fs` はGET/PUTのみ。PUTで `If-Match: *` を使うとファイルと親folderを作れる一方、既存ファイルも上書きできる。安全なcreate-only経路ではない。folder作成、rename、deleteの専用APIもない。これはsource auditの事実で、runtime動作の合格ではない。
- この節は実装前source auditの履歴である。当時は台帳ID126のDesktopImplementation/APIConnection/BehaviorVerificationがNot assessed/Not runで、集計への加算はなかった。後続の実装後状態は本計画末尾を参照。
## 参照する既存台帳

- [136機能トレース](createcode-trace-136.csv)
- [OpenAPI操作の実行記録](../autonomy/api-operation-test-map-2026-11-02.csv)
- Home 156案のアダプター実装記録（`desktop/frontend/src/features/home/HOME_WIDGET_IMPLEMENTATION_STATUS.md`、現在のツリーからは削除済み）
- [S0–S18 surface audit](../autonomy/SURFACE_AUDIT.md)
- [作業履歴と個別検証](createcode-release-roadmap-2026-10.md)
- [Notion 利用可能化進捗シート](https://app.notion.com/p/1c10e12e275d44e9ba40a9d0d8ecad72)

## 2026-11-04 更新: ID126の限定実装とHome 156記録の出典特定

### ID126 — ファイル・フォルダ管理操作

- `POST /api/v1/fs/operations` を追加し、選択したworkspace内での新規ファイル作成、新規フォルダー作成、通常ファイルの名前変更を実装した。既存ファイル/フォルダーを上書きせず、workspace session owner、相対path、symlink親、予約名、保護ディレクトリーを確認する。
- file renameは既存先を上書きしないためhard-link作成後に元pathを除去する。Windows NTFSではfocused test済みだが、hard-link非対応のfilesystemではrenameを拒否し、fallbackはない。source fileの名前変更だけでdirectory renameは対象外。
- Workspace Files panelから作成と名前変更を使える。名前変更ではクリーンな編集中ファイルの参照を追従させる。未保存/競合/復旧draftがある場合は変更を拒否する。削除は未実装。
- focused Go tests `TestFSOperationsCreateAndRenameWithoutReplacing` と `TestFSOperationsRequireTemporaryWorkspaceSessionAndOwner` は成功。後者は実際に一時sessionをAPIで作り、missing/wrong sessionとforeign ownerで無副作用を確認する。新routeのOpenAPI行を `VERIFIED_SUCCESS` にした（OpenAPI 221 operations / map 221 rows）。
- 現frontend全体は`npm test` 386/386、`npm run check`、`npm run build`成功。以前の隔離合成workspace smokeではCodex内ブラウザーからfolder/file作成、rename、duplicate create拒否、editor path追従を確認した。実画面の範囲はそのsynthetic smokeに限り、Wails/WebView2、process restart、delete、Race jobは未確認/未実施。
- 当時の`TestDesktopBrowserHarness`は`/__smoke/complete`通知を送らず10分でtimeoutしたためPASSには数えない。初回記録では操作手順上の通知忘れと推定していたが、後続の区間2でhandler/parent経路を別々に再検証し、この旧runの直接原因は確定できないと訂正した。完了POSTとtimeoutの現行挙動、parentの終了処理は2026-11-05の区間2記録を参照する。検証bridgeを停止し、agent作成tabだけを閉じ、ユーザーの19148 tabは維持した。
- ID126はDesktop/API/BehaviorをそれぞれPARTIALに更新。集計はDesktop 37/136（12 partial）、API 38/136（11 partial）、Behavior 39/136（27 partial）。`Status=implemented` の台帳列を製品受け入れ扱いしていない。

## 2026-11-04 評価更新: ID35 シンタックスハイライト

- `SyntaxHighlight.tsx` を追加し、拡張子から言語を選んで、文字列・コメント・キーワード・リテラル・数値を簡易字句分類する。`Workspace.tsx` は開いたファイルのpathとdraftを渡す。
- TypeScript/Python/Go/JSON/JSONC/Shell/YAML/TOML/CSS/SQL/Rust/Java/C/C++/C#/Ruby/PHP/Swift/Kotlin等の拡張子を判別。未知拡張子はplain text。これは小さなヒューリスティックlexerであり、構文解析器や全言語の意味的ハイライトではない。
- 専用テスト6/6、フロントエンド全体383/383、`npm run check`、`npm run build`成功。隔離Codex内ブラウザーの一時プレビューでTypeScript/Python色分けと文字列中の`//`/`#`の誤着色防止を目視確認。Wails/WebView2の実エディターは未確認のためDesktop/BehaviorはPARTIAL。APIはクライアント内処理のみで変更なし（N/A）。
- 集計はDesktop 38/136（13 partial）、API 39/136（11 partial、ID35のN/A評価を含む）、Behavior 40/136（28 partial）。backend `Status=implemented` は変えていない。

## 2026-11-04 評価更新: ID36 差分ビューアー

- 原因は `Workspace.tsx` のファイル単位Diff絞り込みが、`diff --git a/<path> b/<path>\n` と `+++ b/<path>\n` の単純一致に依存していたこと。Gitがrenameで出す旧パス/新パスの組、空白を含むパスの後ろのタブ、C-quoted pathを正しく扱えず、rename先のDiffタブが空表示になる。
- `diffUtils.ts` を追加し、unified diffの旧/新パスマーカーとrename metadataを解析。C-quoted UTF-8名、削除ファイル、binary diffの通常pathも扱う。All changes表示は従来どおり全体diff。
- `workspace-save.test.ts` の純粋なpath選択検証とReact UI経路で、rename元/先、空白、引用符付きUTF-8、削除、binary pathを確認。特にrename destination `new name.txt` のファイルタブから実際に差分行が表示される。
- focused workspace tests 25/25、フロントエンド全体386/386（101.2秒）、`npm run check`成功。`npm run build`も現worktreeで成功し、HomeDashboard chunk 535.22 kBの既知警告あり。回帰テストは実Gitが実際に出す未ステージ差分を使い、空白と日本語を含むpathのC-quoted markerを確認した。`/api/v1/diff` handlerからの実通信、packaged Wails/WebView2は未確認。API実装とbackend `Status`列は変更なし。
- Desktop/BehaviorをPARTIAL評価として記録。集計はDesktop 39/136（14 partial）、API 39/136（11 partial、ID35のN/A評価を含む）、Behavior 41/136（29 partial）。次はP0 ID36の実Git/Wails経路、その後ID37「差分へのコメント」を確認する。

### Home 156/156 adapter-path 記録の所在・作業場所・日時

- **最終根拠ファイル:** GitHub master の [`desktop/frontend/src/features/home/HOME_WIDGET_IMPLEMENTATION_STATUS.md`](https://github.com/nemuio-o/createcode/blob/master/desktop/frontend/src/features/home/HOME_WIDGET_IMPLEMENTATION_STATUS.md)。統合後の同一ファイルは現在のcheckout `C:\src\createcode-empty-newtab-fix-20261104` と `C:\src\createcode-usability-integration` の両方にある。記録見出しは187行目。
- **実際の作業場所:** `C:\src\createcode-usability-integration`。Gitのworktree固有reflogが、同じworktreeで `codex/usability-integration-20261103` branch上に実装・初期記録コミットが作られたことを示す。よって `createcode-autonomy` のW28-A作業場所だけを探しても見つからない。
- **日時の順序:** `263c9cf4a5a5f04c818c0cc544b2c658f9c656ca`（11/03 12:54:26 JST、adapter実装）；`4a44adb97e50cfdcc0dd7b1d5b5fc13aa1f2b466`（12:55:14、156/156統合検証節の見出し追加）；PR [#80](https://github.com/nemuio-o/createcode/pull/80) merge commit `220d27139501a032bd25e6e4a8607c491e5a5af2`（13:06:48）；merge後の詳細記録 `5d1e6c1bf30bc53bb7f0ab73186de94db19891f4`（13:17:15、同じworktreeでbranchを `docs/current-usability-runtime-20261103` に切替えた後）。
- **記録場所がずれて見える理由:** `C:\src\createcode-autonomy` の現checkoutは `codex/home-widget-w28a-20261103`、HEAD `0988fd2` の過去作業treeで、同じstatus fileは177行しかなく156/156の最終節を含まない。W28-A時点では113/156だった。最終節は別のintegration worktreeからPR #80に統合された。
- **証拠の限界:** commit単体に絶対パスは保存されないが、worktree固有reflogは上記worktreeとbranch切替を記録している。これはGit履歴の作業場所根拠であり、OSレベルのプロセス実行履歴そのものではない。
- **評価境界:** adapter audit 156/156、source-missing 0は設計/adapter経路の記録。製品受け入れは引き続き0/156であり、19案は端末内手入力。P2 Home受け入れは未完了。

### 次の作業

区間1/2完了。区間3/4の過去完了記録は当時のdirty worktree上の結果で、個別source SHAが記録されていない範囲をそのままcurrent-HEAD PASSにしない。今回、現行checkpointでP0認証・境界・重複・復旧・承認のfocused Go testsを再実行し、同じCodex IAB URLの新規tabで接続と既存の合成session/run履歴を確認した。`run-lifecycle.mjs` の現行Chromium E2Eも区間4主要操作の根拠として再利用する。次は区間5として136 feature/221 API crosswalkを現行SHAに結び直し、P0でDesktop未提供のID 39/50/120/122/124を優先順と安全な実装境界に分ける。区間6 packaged Wails、区間7 Home 156画面受け入れ、区間8利用者ガイド、区間9同一SHA最終監査は未完了。Raceは並行コードまたは条件が変わった場合だけ対象を絞る。必要な隔離受け入れで既存データを使うことはユーザーが許可済み。

## 2026-11-04 追記: Wails ID37とGit 500診断

- 開発起動Wails v3 beta30 / WebView2 156.0.4314.58で、隔離 `TestDesktopBrowserHarness` をPASS（236.48秒）。合成 `review.go` の差分行からコメントを1件保存し、決定的local runnerで意図的な初回応答失敗を表示後、明示Retryで完了、Resolve後にShow resolvedで解決済みカードを確認した。Reopenをクリックした直後のAXでは状態はResolvedのまま、ボタンはdisabledだった。処理中の一時状態か失敗かを見分ける前に検証画面を閉じたため、再開動作は未確認。packaged Wails受け入れではない。
- Wails Diff panelはserver-backed Working changes 1 fileと `return "base"` → `return "changed"` の差分を描画した。今回のsmokeでは過去のGit 500を再現せず、対象route / 基礎OS errorはなお不明。過去6件のWailsと2件のbrowserの500は根本原因未確定の履歴として保持する。
- Git read routeがprocessを起動できない場合は固定route・stage・数値OS errno、Git subprocessが非zeroで終わる場合は固定route・exitCodeを記録し、生のpath・command・outputは記録しないよう診断を追加した。これで次回発生時の切り分けは可能になるが、未再現の過去障害を修正した証拠にはならない。
- focused `go test ./cmd/createcode -run '^(TestWorkspaceGitInvocationFailureDiagnosticIsRouteSpecificAndRedacted|TestWorkspaceGitCommandFailureDiagnosticIsRouteSpecificAndRedacted|TestWorkspaceGitRequestDoesNotReportCancelledRequestAsGitFailure)$' -count=1 -timeout=3m` PASS（0.203秒）。
- このsliceは一時SQLite/workspace、隔離WebView2 profile、決定的local runnerを使用。既存ユーザーデータ・Race job・外部providerは未使用。主要Runは2件（初回意図的失敗とRetry成功）、保存コメントは1件で、重複実行のRace測定はしていない。

## 2026-11-04 評価更新: ID36/ID37 API・ブラウザー・Wails経路

- `Workspace.save()` の成功経路が親の `onRefresh()` を呼ばず、PUT成功後も親 `App.tsx` が取得する `/changes` と `/diff` の表示が古いまま残る欠陥を確認した。保存成功後に `props.onRefresh()` を呼び、依存配列にも追加した。`workspace-save.test.ts` に1回のPUT、保存状態、親refresh 1回を検証する回帰を追加した。
- `npm test` はmerge回帰を含め387/387 PASS（104.45秒）。`npm run check` と `npm run build` PASS。ViteのHomeDashboard chunk 535.22 kB警告は残る。
- Codex内ブラウザーの隔離 `TestDesktopBrowserHarness` PASS（491.22秒）。実際の `GET /api/v1/diff` が返す合成Git workspaceを開き、修正前は保存後の一覧が1件のまま、手動Refreshで2件に増えることを再現。修正後は手動Refreshなしで2件となり、選択中 `example.go` の変更行が表示された。ID37では1件の合成コメントを保存し、意図的なassistant応答失敗を表示、ユーザー操作のRetryで決定的なlocal test runnerが完了、Resolve後にresolved表示を確認した。
- 開発起動したWindows Wails v3 beta30 / WebView2 156.0.4314.58で別の隔離 `TestDesktopBrowserHarness` PASS（267.20秒）。合成 `example.go` を `native-updated` に編集・保存し、Diffで `Working changes` 2 files と該当行を確認。これはgo runによるnative Wails開発起動で、packaged Release成果物の受け入れではない。ハーネス停止後のAPI切断画面は確認したが、実API停止・再起動後の接続復帰は試していない。
- Git失敗ログはこのWails試験中に6件、直前のブラウザー試験中に2件あった。source auditでは `git failed / the git command could not run` が `finishWorkspaceGitRequest` から出ること、同関数を呼ぶrouteは `GET /api/v1/changes` と `GET /api/v1/diff` の2つまで絞れた。ログにrouteと基礎OS errorがないためどちらの要求かは不明。成功した差分表示の証拠と、断続的な500を別々に扱う。回帰性や根本原因は未確定で、次に識別可能な安全なroute/stage loggingが必要。
- この2試験では一時SQLite/workspace、fake/local test runner、隔離ブラウザーprofileを使用。既存ユーザーデータ、Race job、外部provider/token/costは未使用。synthetic fixtureの実行であり実ユーザーworkspaceの動作保証ではない。
- ID36はAPI/ブラウザー/開発Wails経路を確認したが、間欠500とpackaged Wails未確認のためPARTIAL。ID37はブラウザーの保存/Retry/Resolveを確認したが、Wails/実provider未確認のためDesktop/BehaviorをPARTIALにした。CSV再集計はDesktop 38/136（15部分）、API 38/136（11部分、ID35 N/Aを含む）、Behavior 42/136（29部分）。

## 2026-11-05 区間2完了: acceptance harness完了通知・終了処理

- **追跡結果:** Go handlerは認証済みPOSTをbuffered completion channelへ非ブロッキングで送りHTTP 204を返す。test waiterは通知かtimerをselectし、未着は明示 `t.Fatal` として終了する。Go側の通知/期限動作は隔離試験で正常だった。
- **親runnerの欠陥:** `run-lifecycle.mjs` と `notification-during-run.mjs` は両方ともsmoke serverを120秒で切り、Go testは180秒で切る不一致があった。さらにnotification runnerはPOST後にGo test exitを確認せず500msでprocess treeを強制終了し、Go test失敗をE2E成功と取り違え得た。以前の10分timeoutの直接原因は、この過去runの記録だけでは確定できない。
- **修正:** 両runnerの期限を既定10分/11分へ整合し、`CREATECODE_UI_SMOKE_DURATION` / `CREATECODE_UI_SMOKE_GO_TIMEOUT` で上書き可能にした。notification runnerはHTTP 204後にGo exit 0を待つ。失敗時はcompletion POSTを一度だけ試し、最大30秒待ち、期限後は子process treeを停止して全子process exitを待つ。SIGINT/SIGTERMでもブラウザーとchild processesを閉じ、終了を待つようにした。
- **検証:** 直接Go smokeの完了通知はHTTP 204、`TestDesktopBrowserHarness` exit 0（12.51秒）。未通知は設定3秒で明示timeout、exit 1（4.10秒）。`node scripts/ui-e2e/notification-during-run.mjs` はE2E PASS、Go exit 0、cleanup完了。`node scripts/ui-e2e/run-lifecycle.mjs` はHTTP 204、Go exit 0、SSE cancel event 2をLast-Event-ID 1から1件回復し、allow/deny・response-loss・401/403/503確認後にchild cleanupまでPASS。4秒deadline注入ではE2Eが失敗を報告し、Go exit 1後にchild cleanupを完了。TTYからのSIGINTでもE2Eは非ゼロ終了し、Go exit 1と全子process終了を報告した。停止後は各試験用portにlistenerなし。
- **最終revisionの追試:** `scripts/ui-e2e/notification-during-run.mjs` は正常経路でNode exit 0、`TestDesktopBrowserHarness` PASS（34.20秒）、unread/read screenshot保存、child終了。Temp directoryをunread screenshot pathに渡す制御failureでは、finallyがRunを`cancelled`にしてからcompletion POST=204、Go test PASS（34.20秒）、child終了を確認。故意に誘発したbrowser failureを伝えるためNode exit 1は期待値。18092/19168/15243の終了後TCP probeはすべてfalse。
- **根本原因と限界:** 初回failure injectionはactive test Runを残し、test teardownが`asynchronous runs did not finish before test storage cleanup`で失敗。finallyからRun IDを参照して未終了Runをcancel/terminal確認し、その後fallback POSTする修正を行った。正常経路ではGo終了後にAPIへ再queryしない。過去に報告された900秒timeoutの直接発生条件は当時のartifactがなく未確定。Go smoke logのfixture外workspaceに対するGit exit 128/129診断は残るが、今回のtest resultはPASSでありcompletion経路とは別。
- **環境と限界:** Playwright Coreが規定Temp locationに無かったため、E2E用packageを `%TEMP%\\opencode\\ui-e2e` に `--no-save` で追加（repository manifest変更なし）。全試験は一時SQLite/workspace、local fake provider、隔離Chromiumと専用portsを使い、ユーザーの19148 tab/通常データ/外部providerは使わなかった。Go concurrency/product codeは変更していないためRaceは実行していない。失敗runの診断workspace/screenshotsはTempに残す。実ブラウザーE2Eの証拠はpackaged Wails/native acceptanceを意味しない。
- 区間2完了条件は満たした。次はP0 auth/boundary/idempotency/recovery/approvalの差分だけを監査し、同一source/inputの既存PASSを再利用する。

## 2026-11-05 区間3/4照合と区間5開始

- **過去記録の照合:** Notionには2026-11-04付で区間3（P0境界/重複/復旧/承認）と区間4（同一session主要操作）の完了記録がある。記録時の `HEAD=e6159f6` はbaseline treeで、試験はdirty worktree上の変更を含んでいた。現在のcheckpoint `886cf87` はそのdirty差分をコミットしたtreeで、`git diff e6159f6..886cf87` に複数の関連Go/UIファイルがある。旧記録に各対象のsource hashがないため、それだけではexact-SHA証拠と断定しない。
- **現行SHAのP0追試:** `go test ./cmd/createcode -run '^(TestTemporaryWorkspacePathAliasAuthorization|TestTemporaryWorkspaceAPIsRequireSessionAndSubjectOwnership|TestTemporarySessionWorkspaceAssociationRequiresOwner|TestTemporarySessionRevertCannotEscapeAssignedWorkspace|TestTemporarySessionChangesAndCheckpointsRequireOwner|TestTemporarySessionDiffCommentRoutesRequireOwner|TestParallelReplayRequiresTemporaryWorkspaceOwner|TestIdempotentPromptReplay|TestIdempotencyMismatch422|TestIdempotencyInFlight409|TestIdempotencyStatusCanResolveSessionCreationAndPrompt|TestPromptUnknownOutcomeSurvivesHardProcessRestartWithoutReplay|TestBuildShellApprovalAllowAndDenyEndToEnd|TestConcurrentPromptSameSessionConflicts|TestQueueRunDoesNotClaimBeforeServerCapacity|TestQueueWorkerCancellationLeavesJobQueuedWhileWaitingForCapacity)$' -count=1 -timeout=6m` PASS（package 12.607秒）。合成token/session/workspaceとfake providerで、Windows junction path alias、owner拒否、拒否後のデータ保全、idempotency/hash mismatch/in-flight、再起動後unknown no-replay、approval allow 1/deny 0、同一session競合、queue capacityを確認。広域Raceは未実施。
- **内部状態の現行追試:** `go test ./internal/run -count=1 -timeout=4m` PASS（5.263秒）、`go test ./internal/session -run '^TestApprovalStateSurvivesStoreRestart$' -count=1 -timeout=2m` PASS（0.615秒）、`go test ./internal/tool -run '^(TestPathWithinRoot|TestResolveSymlinkEscape|TestResolveRelativePathsStayConfined|TestResolveExtraRootSymlinkEscape)$' -count=1 -timeout=2m` PASS（0.289秒）。UNC/network share、volume GUID、hard link、同時reparse置換、OS ACL/DACL/DPAPIの実利用保証は未確認。
- **主要操作の現行証拠:** 現行 `scripts/ui-e2e/run-lifecycle.mjs` は隔離ChromiumでPASS済み。SSE gap replayを1回、cancel、Build allow/deny、Diff確認、応答喪失後の手動同一key再試行、workspace mismatch 409、副作用0、401/403/503復帰を確認。今回のrunner修正後にGo test自然終了と子process cleanupまで確認した。外部providerなし。これはpackaged Wails受け入れではない。
- **Codex IAB再接続:** 既存19148 tabのbindingは `browser.user is unavailable` で取得できなかった。Codex内ブラウザーで同じURLを新規tabとして開き直すと、AX上 `Server connected`、既存の合成session/Run履歴、workspaceを確認できた。元のユーザーtabを操作・reloadしていない。この結果は新規tab接続の証拠で、旧tabがサーバー断だった原因の確定ではない。
- **区間5の台帳差分:** 136機能のP0 48行は3列すべて根拠記入済みだが、DesktopはNot found 5 / PARTIAL 24、API PARTIAL 20、Behavior PARTIAL 39 / PASS 2。全136ではDesktop Not assessed 76、API Not assessed 76、Behavior Not run 74、Evidence空欄74。OpenAPI/test mapは221/221でruntime statusはすべて `VERIFIED_SUCCESS`、literal test source欄の空欄は49（テスト不存在の証明ではない）。Home adapterは156/156、source-missing 0だが製品受け入れは0/156。ID 39/50/120/122/124のDesktop flowが具体的なP0欠落。
- **次の一手:** phase5はID 124「異常終了後の復旧ウィザード」の既存API/UI境界と受け入れ契約を確認し、実装範囲を決める。同時に221 APIと136機能のcrosswalkで、成功経路だけ・拒否/副作用/再起動未評価の行を分類する。No-admin、unknown outcome、既存Runsは自動実行/再送しない。未定義の復旧選択肢を作り込まず、まず仕様の根拠がある最小UIを切り出す。

## 2026-11-05 区間5 P0契約照合

- **現行SHAのP0再確認:** `886cf87f50fb63a19c8bd94523b3b9da82ca1fe4` で、P0のID 39/50/120/122/124に関係するbackend契約をfocused rerunした。`go test ./cmd/createcode -run '^(TestCheckpointAndRevertEndpoints|TestTemporarySessionChangesAndCheckpointsRequireOwner|TestSetupEndpoint|TestSetupAndDevserverEndpoints|TestSetupCmdValidation|TestSetupCmdRunNeedsYes|TestExportImportRoundTrip|TestBackupEndpoint|TestBackupVerifyEndpoint|TestBulkExportImport|TestBulkImportRollsBackEntireBundleOnLaterFailure|TestBulkExportPagesIncludeArchivedAndTrashedSessions|TestBulkExportRequiresSnapshotForContinuation|TestBulkExportRejectsContinuationAfterSessionMutation|TestRestoreEndpoint|TestRecoveryEndpoint|TestInitNonInteractiveAndIdempotent|TestInitProtectsExistingSettingsAndForce|TestInitVerifyTimeout|TestInitVerifySuccess|TestInitJSONReportHasNoSecret|TestInitMissingKeyNonInteractive|TestInitArgValidation|TestOnboardCmd|TestOnboardCmdMissingKey|TestOnboardCmdErrors)$' -count=1 -timeout=8m` PASS（5.929秒）。`go test ./internal/session -run '^(TestExportImportRoundTrip|TestExportImportPreservesTrashedState|TestExportImportPreservesMessageTimesCommentsAndAssociation|TestImportRejectsMismatchedMessageTimestamps|TestExportRevisionTracksEveryExportedTableMutation|TestExportRevisionTracksInsertUpdateDeleteForEveryExportedTable|TestImportPreservesDiffCommentPromptIdentityAfterIDCollision|TestImportRemapsEditedDiffCommentPromptIdentityAfterIDCollision|TestImportRegistersAssociatedProject|TestImportPreservesTokensAndTimestamps|TestImportRollsBackSessionWhenProjectRegistrationFails|TestImportRollsBackProjectUpdateWhenMessageInsertFails|TestImportPreservesSessionModeAndFlags|TestBackupAndVerify|TestIsDatabaseBackupContent)$' -count=1 -timeout=5m` PASS（5.430秒）。`go test ./internal/run -run '^(TestPrepareRecoveryClassifiesCrashState|TestPrepareRecoveryKeepsJobAndChildRunLinked|TestPrepareRecoveryIsIdempotentOnCleanState|TestRecoveryLeavesOwnedIntentUnknownWithoutReplay|TestReconcileMarksExpiredAsUnknown)$' -count=1 -timeout=3m` PASS（1.771秒）。
- **合格範囲:** 上記は隔離DB/temporary workspaceを使うbackend/CLIテストであり、P0の画面未提供を埋めない。ID 39はcreate/list/revert backend動作とowner boundary、ID 50はsetup検出とCLIの明示実行ゲート、ID 120は既存bundleの一部export/importとbackup integrity、ID 122はCLI init/onboard、ID 124はunknown状態の分類と重複しないreconcileを確認した。ID 120のbundleはevents、approvals、notifications、errors、Run ledger、global project metadataを含まず「完全なportable export」ではない。
- **ID 124の実装境界:** `GET /api/v1/recovery` はadmin middleware配下で、interrupted unknown Runsを返し、認証sessionの一時workspace所有者をさらに絞る。`POST` はadmin認証とIdempotency-Keyが必要で、期限切れlease等の分類/cleanupを行うが再実行はしない。既存Run履歴にはunknown outcomeの警告がある。設計資料は「復旧ウィザード」としか定義せず、unknownな外部副作用をどう解決・確認済みにするかは定義していない。このため「再開/再送」「自動reconcile」UIは追加しない。Wails再起動の観測後、確認できる選択肢を明文化してからUI契約を決める。
- **crosswalk候補の精密化:** `git diff --name-only e6159f6..886cf87` は127 path。明示フィルター（`docs/`・`scripts/`・`*_test.go`・`.test.`除外、Go/TS/JS/CSS/HTML source）では53 source pathsが44 feature rowsのEvidence欄と一致し、内訳はP0 36 / P1 7 / P2 1。これは再評価候補であって挙動変更の証明ではない。44行のうちP0はDesktop状態prefixがNot found 5（ID39/50/120/122/124）、PARTIAL 16、その他15。これも状態の粗い仕分けであり、各rowを実diff hunkと既存検証記録に結び直す。前回の54 source pathsは分類条件が記録されていなかったため、明示フィルターの53を現行比較値とする。221 API operation mapは221個の一意IDで、全操作のruntime statusは`VERIFIED_SUCCESS`。literal test source field空欄は67から49へ減少した。HTTPテスト本文を確認して18 operationのsource/lineを記録し、workspace-association GETは実際に成功読み取りとforeign owner拒否を含むTestTemporarySessionWorkspaceAssociationRequiresOwnerへ結び直した。runtime statusは変更していない。source fieldだけでテスト不存在とは判定しない。
- **区間5の完了条件:** 136 feature rowsと221 operationを現在のsource/test evidenceへ結び直し、成功だけ/拒否・副作用・再起動未確認を分離する。source path一致は候補抽出にだけ使い、未確認へ機械的に格下げしない。P0画面ギャップの順番を決め、同一対象/入力の過去合格は再実行しない。
- **P0実装順の暫定案:** (1) ID 39 checkpoint UI（既存backendを使い、変更前の復元点を利用可能にする）、(2) ID 120 export/import/backup UI（portable bundleの欠落データとbackup復元境界を明記してから）、(3) ID 50 setupとID 122 first-run onboardingを一つの導線として実装（検出は自動、依存導入は利用者の明示操作だけ）、(4) ID 124 recovery UIはWails再起動受け入れとunknown outcomeのユーザー選択が定義された後。これは調査後に見直す暫定順で、6/7の実利用結果が依存関係を変え得る。
- **次の一手:** 残る44候補行について実diffと既存検証記録を対応づけ、221 API mapの49 source-candidate空欄をP0/認可/副作用で優先度付けする。完了後に区間6へ移り、packaged Wailsで起動、認証・設定保存、異常終了/再起動を実証する。Raceは並行処理コードまたは試験条件に差分がないため今回も実行しない。

## 2026-11-05 区間5 checkpoint restore の競合・再送対策

- **根本原因:** revertは以前、要求の`cwd`をrestore rootとして使い得た。最初の境界修正後も、previewの後にユーザー編集が入ると保存前内容で上書きし、応答喪失後の同じPOSTを再送するとその時点の変更を再度巻き戻し得た。またactive-run確認が読み取りだけで、確認直後に同じsessionのrunを受け付ける競合があった。非Git workspaceでは共通workspace lockがno-opだった。
- **修正:** 通常sessionは保存済み`Session.CWD`、temporary sessionは割当rootに固定。GET checkpointsはcheckpointed pathの現状とSHA-256 revisionを返す。POST revertは直近previewの`expectedRevision`を要求し、checkpointed fileの内容またはcheckpoint entryが変化していれば409にする。同じsessionのrun lockとworkspace lockを取得してから検査・restoreし、非Git directoryも正規化した絶対path単位でworkspace lockする。これにより同じsession内のrunとrestore、同じnon-Git rootのoperationsを直列化する。
- **current-worktree verification:** focused checkpoint/lock/authz and OpenAPI tests PASS; `go test ./cmd/createcode -count=1 -timeout=8m` PASS（413.837秒）; `go test ./internal/checkpoint -count=1 -timeout=3m` PASS; `go test -race ./cmd/createcode -run '^(TestLockWorkspaceSerializesNonGitDirectory|TestRevertRejectsActiveSessionRun|TestRevertRequiresCurrentPreviewAndRejectsReplay)$' -count=1 -timeout=5m` PASS（5.710秒、race reportなし）; `git diff --check` PASS（CRLF normalization warnings only）。OpenAPIは178 paths / 221 operationsで、preview/revert operation rowsを更新。CSV parserでfeature ledgerを136行・全行11列と確認。
- **残る境界:** APIと回帰testのみでdesktop consumerは未実装。複数ファイルrestoreはatomic transactionではなく、OS外部processによる同時書き換えも完全には防げない。session root自体のsymlink/reparse retargetに対する保存時identity保証は未確認。UIを作る前にこれらを受け入れ条件として扱い、失敗/partial restoreを隠さないこと。packaged Wailsでは未検証。
- **次:** 区間5の44 feature候補と49 API source-candidate空欄を、実diff hunk・runtime test名・過去合格SHAに結び直す。API mapのsource field countは実source entry数と一致し、参照ファイルの不存在/行番号範囲外は0件。HTTPテスト本文との照合で18 operationのsourceを追記し、workspace-association GETを認可テストへ結び直した。ID39 desktop flowの前にroot identityとrestoreのpartial-failure表示を確認する。その後は区間6のpackaged Wailsで実際の起動・設定保存・crash/restart観測へ進む。workspace-lock変更の対象Race確認はPASS済み。


## 2026-11-05 区間6 packaged Wails 準備・実行阻害

- **配布物build:** current source treeから `desktop/frontend` の `npm run build`（TypeScript check + Vite）、CLI `go build -trimpath ./cmd/createcode`、Wails desktop `go build -trimpath .` が成功。既存node_modulesを消す `npm ci` は実行していない。HomeDashboard chunk 541.51 kB のVite警告は残る。
- **artifact:** 一時領域 `C:\Users\dev\AppData\Local\Temp\createcode-phase6-20261105-050347-18d804ab8fb74b088e7f0d1df553c102` にexeと配布ファイルを配置し、zip内容（desktop exe, CLI exe, README, LICENSE, Start script）を確認。zip SHA-256 `6c550be28241b981095540b1f31d653a280eab109fd84ed9e6493c663d81e932`、desktop exe SHA-256 `6c4ee40b7607ee259eb15eda5621d163d8231e6599488d8fcb0c94d6a45d0c9a`。これはbuild evidenceであり、配布アプリの起動/接続受け入れではない。
- **DPAPI/ACL/API境界:** `cd desktop; go test -run "^(TestDPAPIProtectsDraftForCurrentUser|TestDraftRecoveryDirectoryHasCurrentUserOnlyDACL|TestNativeDraftStoreRoundTripsEncryptedAtomicFile|TestDraftStoreEncryptsAndScopesRecovery|TestConnectionValidatesCredentialsWithoutExposingToken|TestConnectionClassifiesUnavailableAndUnexpectedUpstream|TestRecoveryScopeSeparatesCredentialIdentityWithoutExposingToken|TestBridgeAuthorizationAndOrigin)$" -count=1 -timeout=3m` PASS（1.288秒）。テストfixtureは一時領域を利用。README/source上、server credentialはプロセス内のみでUI storageへ永続化しない設計。
- **native UI blocker:** Computer Use `@oai/sky` kernel初期化がreset前後とも `failed to write kernel assets (os error 3)` で失敗。app discovery前に停止し、Wails exeとAPI serverは起動していない。既存19148 tab、user database、credentialは操作していない。よってGUI接続、設定保持、DPAPIの実アプリ再起動回復、packaged WailsのACLは未受け入れ。
- **次の一手:** Computer Use helperが利用可能になった時点で、上記同一artifactを一時API DB・synthetic token・隔離 `LOCALAPPDATA` に接続して起動し、settings save/load・credential非永続化・DPAPI draft recoveryを確認する。helper阻害中はphase5のP0 crosswalkとUI契約の作業を進め、development browser結果をnative acceptanceに代用しない。


## 2026-11-05 区間5 checkpoint restore UI追加

- **実装:** Workspaceのヘッダーに「Restore files to before this session」操作を追加。ダイアログは自動記録されたsession開始前のファイル状態を説明し、変更対象pathと「再作成/置換/削除」の内容を表示する。最新previewのrevisionを添えて明示操作した場合だけPOSTし、セッション実行中・stale revisionはAPIの409で拒否する。未保存editor draft、保存中、conflictがあれば復元を無効化する。
- **応答不明/途中失敗:** mutationを自動再送しない。HTTP 5xxまたはtransport failureでは、一部適用の可能性を表示し、最新のpreviewをGETで再取得する。最新状態を取得できない場合はサーバー接続復帰まで再送しないよう案内する。backendの複数file restoreはatomicではないため、その限界も常時表示する。
- **検証:** CheckpointRestoreDialog.test.tsx focused 3/3 PASS（対象path/action表示とrevision payload、5xx時POSTは1回で止まりpreview GET、未保存draft時のdisable）。npm test 397/397、npm run check PASS、npm run build PASS。Vite HomeDashboard chunk 541.51 kBの既知警告あり。git diff --check PASS（既存CRLF警告のみ）。
- **Codex IAB:** Computer Useで作業用tab 26を同じ19148 URLに新規作成し、Server connectedと合成workspace/sessionをAXで確認。復元ダイアログを実表示し、対象sessionに復元対象がない状態と操作disabledを確認。データ変更は行わず、元のuser tab 1は操作していない。これはCodex browser開発画面の証拠で、Wails packaged/native受け入れではない。
- **ID39評価:** Desktop状態をNot foundからPARTIALへ更新。UIがあることと利用可能を区別し、root symlink/reparse retarget時のpersisted identity、multi-file atomicity、packaged Wailsでの画面検証を未完了として残す。backend Status=implementedは変更していない。
- **残作業と順番:** 1) 区間5の44候補と221 APIの変更影響を現行source/testへ対応づけ、P0拒否・副作用差分のみ補う。2) checkpoint restoreのmulti-file partial-failureを安全に再確認・復旧できる契約にする。stale preview、後続編集保持、明示restore、reloadは合成browser fixtureで受け入れ済み。3) この最新UIを含むartifactを再buildし、隔離API DB・synthetic token・isolated LOCALAPPDATAでpackaged Wailsの初回起動、接続、設定、credential非永続化、DPAPI crash/restartを確認する。4) ID120 bundle範囲を正確に表示するexport/import/backup UI、5) ID50+122 setup/onboarding、6) unknown outcomeを再送しないID124 recovery UI、7) Home 156画面の受け入れ、8) 実証済み手順だけの利用者ガイド、9) 同一SHA/成果物の最終監査・統合を進める。Wails gateはID120等の変更を配布物で受け入れる直前に再実施する。


## 2026-11-05 区間5 API operation provenance update

- **変更:** API operation map 221行のliteral_test_sources空欄49件を、各row既存runtime_testsに列挙済みのGo test function declarationへ結び付けた。ファイルと開始行を記録しliteral_source_countも更新。
- **検証:** operation ID重複0、source欄空欄0、source_count不一致0、参照file不在/line範囲外0。49個のtest nameはそれぞれ単一のfunction declarationに解決した。既存のVERIFIED_SUCCESS runtime_statusは変更せず、testも再実行していない。これはprovenanceの穴を埋めた結果で、個々のendpointのHTTP method・成功・拒否・副作用を新たに受け入れた証拠ではない。
- **crosswalk作成（2026-11-05 07:38 JST）:** `docs/archive/createcode-feature-diff-crosswalk-2026-11-05.csv` に44行を固定した。定義はbaseline treeからの58 production source pathと136 ledgerのEvidence pathの43行一致に、current restore hunkのID97を加えたもの（P0 36 / P1 7 / P2 1）。ID97はworkspace restore境界の直接影響だが、元Evidenceにsource pathがなく、path-only抽出では欠けていた。ID39/97の直接current-hunk pathsと既存証拠/未解決境界を記載し、他42行は共有ファイル名一致だけでは再試験していない。
- **SHAと再利用の限界:** ID39/97の現行Go source/testは14-file manifestとして記録し、SHA256 `66b8a9fc27688f2b4cec4865a1c1dc49e33fe862c75b803f9a88a70e893e44aa` を算出した（相対path順の`path|file-SHA256`各行をUTF-8連結してSHA-256）。このsource状態でfocused Go testsとbrowser harnessを実行。以前の他42行のPASS記録にはtest-time source SHAがないためcurrent-SHA PASSへ格上げしていない。古い7-file digestは再現できるmanifestを記録していなかったので、上記の再現可能なmanifest digestに置換した。
- **区間5状態:** 44行のsource/hunk候補は記録済み。過去PASS42行のhistorical test-time source SHAと副作用経路は未結合。CI/test artifactからSHAが復元できる行のみ照合し、復元できないP0の未受入れ安全分岐をfocused testで確認する。ID39 populated restore browser受け入れは完了、multi-file partial-failure契約は未完了。Home 156 adapterは再監査しない。

## 2026-11-05 08:51 JST — historical phase-5 checkpoint

- **当時の位置:** 区間5/9。crosswalkのprovenance分類は閉じ、ID50/122（初回利用・環境セットアップ）の導線分析を開始。現baselineからcurrent worktreeのpath unionは142（tracked 136 + untracked 6）。Git statusはtracked変更25 / untracked 6 / staged 0。inventory CSVとpath集合の欠落/余分0。crosswalkは44候補（P0 36 / P1 7 / P2 1）。API mapは221/221一意、literal source空欄0、source count不一致0、参照先file/line不正0。`VERIFIED_SUCCESS`は成功経路記録で、全operationの拒否・失敗・副作用・再起動受け入れを意味しない。Home adapter 156/156と画面受け入れ0/156も別。
- **ID50/122 source trace:** Desktop READMEと`desktop/main.go`はWails appを既存serverのclientとして起動し、serverの起動は別操作としている。最初の接続はSettingsのURL/token formを使い、tokenはbridge process memory内のみ、UI storageには書かない。失敗したcandidate接続は成功時のみbridge設定を置き換える。HomeにはAdd project/New section、Shellにはsession/workspace単位のterminalがある。backendの`GET /api/v1/setup`はdependency install stepを検出するだけで、frontend consumerがなくCLI `createcode setup --run --yes`もしくは明示操作でしか実行しない。ID50/122 Desktop経路はNot foundのまま。これらはコード/README上の事実であり、Wails画面受け入れではない。
- **この小区間の受け入れ計画:** (1) disconnected first-use画面で、Desktopはserverを自動起動しないことと、既存Connection dialogから接続する手順を短く案内する、(2) connected・fresh serverでAdd project/New sectionの選択を示し、初回完了状態は保存フラグではなく実際のprojects/sessionsから導く、(3) session Shellにread-only setup detectorを追加し、検出commandを表示・shell入力へstageできるが自動送信しない、(4) cancel/failure/restartで現在のserver/auth設定を上書きしないことをfocused testsで確認する。tokenは設計通りmemory-onlyで再起動後の再入力を明記し、保存先を新設しない。server起動・dependency install・provider call・ユーザーデータは使わない。実装開始前のコード差分はまだない。
- **証拠の限界:** 44行すべてにCurrentTestResult、CrosswalkDisposition、HistoricalTestSHAStatusあり。過去PASS 42行はtest-time source SHAが現記録に残らず、現行SHA合格として再利用していない。ID39は16-file source manifest `de4fb113dd5959da1d1b62386227690666792c9c13bd9b4b9491f24c50ebab99`、ID97は14-file manifest `27b89fd39028e523105417ef35e91ef9fa66f97f8edcaa62cfc83a782a43601d`で現行focused testsを結び付けた。crosswalkの131 operation rowsはchanged sourceに接する候補数で、実行済みテスト数ではない。旧90 tracked + 21 untracked（111）の作業記録には個別path一覧がないため、142件とのpath単位比較はできない。
- **対応修正:** `cmd/createcode/serve_git_test.go::TestLockWorkspaceSerializesNonGitDirectory`はFeature ID 39のworkspace lock証拠。ID 102は実行capacity制限であり、この二つのlock取得を直列化するテストでは検証されない。inventoryの誤ったID 102対応を削除した。`lockPromptWorkspace`とGit操作は同じ`gitActionLocks`を利用することをsourceで確認した。
- **ID39 root identityと復旧実測:** Windows上で`filepath.EvalSymlinks`はjunction targetではなくalias pathを返すため、Windows root identityをhandle final path + volume/file IDへ変更。junction retarget preview/stale-POST 409、legacy alias拒否、履歴root分離、別root restore拒否をfocused testsで確認。Codex IABの合成workspaceでは、preview後のlater editをstale restoreが409として保持し、preview更新後の明示操作が1 fileを復元。Go側hashとreload後のeditor表示がoriginalに一致し、次のpreviewは0 changesだった。今回、synthetic HTTPで2件目の親pathを妨害し、1件目のみ復元→safe partial 500→preview上は残るpathだけactionable→妨害除去後fresh revisionの明示POSTで残り1 fileを復元→actionable changes 0を確認。5xxからはfilesystem pathとOS原因を隠し、部分件数のみ返す。Desktop評価はPARTIALのまま（部分失敗を実画面で操作する確認とpackaged Wailsは未実施）。
- **ID39実装・回帰:** `Revert`は全pathを副作用前に検査し、`Remove`はNotExist以外を失敗として返し、Mkdir/write/deleteの失敗を内部errorに適用済み件数と結び付けた。HTTP 500は既存のprivacy方針を維持し、相対path/OS原因を含めずsafe countsとpreview確認案内だけを返す。Handlerはpreviewで変化するentriesだけを処理するため、残件の再実行で既に戻ったファイルを再書き込みしない。`CheckpointRestoreDialog`の4件は500後の残件refresh/再送なし、およびserver commit後の応答消失を模擬したrefresh/no-replayを確認。
- **検証:** `go test ./internal/checkpoint -count=1 -timeout=2m`全件PASS（1.025s）、選択した`cmd/createcode` checkpoint/workspace-boundary 7件PASS（2.794s）、`CheckpointRestoreDialog.test.tsx` 4/4 PASS（3.380s）。`git diff --check`はPASS（既存のLF-to-CRLF警告のみ）。以前のCodex IAB one-file restore harnessは235s PASS、完了204、Go自然終了0。full `go test ./cmd/createcode`は過去に426.122秒後、rootless fixtureの`TestFilesHistoryEndpoint`でFAILしており、full package PASSとは記録しない。
- **P0現状集計:** 48行中、DesktopはNot found 4（ID 50/120/122/124）、PARTIAL 25、その他19。APIはPARTIAL 19、BehaviorはPARTIAL 38、その他10。未提供4件は実装作業、PARTIAL行はsurface別の受け入れ根拠を埋める候補であり、ledgerのbackend `Status`だけを完了扱いしない。
- **今回のcrosswalk結果:** 44候補のsource path、直接current hunk、ledger status/evidence/limitationをCSVへ記録した。feature-specific current dirty hunkはID39/97のcheckpoint/workspace restore。non-Git Git-action lockはcheckpoint/restoreと同一`gitActionLocks`なのでID39の補助証拠であり、ID102のexecution capacity証拠ではない。UI smoke runnerは136 feature rowではなく区間2に所属。その他のfeature行はpath overlap候補として既存PARTIAL/Unknownを保持。
- **workspace境界focused回帰:** `go test ./cmd/createcode -run '^(TestCheckpointPreviewAndRestoreRejectRetargetedWorkspaceSymlink|TestCheckpointPreviewRejectsLegacyCheckpointForAliasedWorkspace|TestRevertCannotTargetAnotherSessionWorkspace|TestTemporarySessionRevertCannotEscapeAssignedWorkspace)$' -count=1 -timeout=3m` PASS（1.668s）。合成junctionを別rootへretarget後、古いpreviewを使うPOSTも409となり両rootのファイルは不変。通常sessionのcross-root指定、temporary-session assigned-root逸脱、legacy alias preview拒否もPASS。単一機能のfocused testsであり全package PASSではない。
- **台帳反映:** ID39はretarget後のGET preview/POST拒否を、ID97はsession外rootを指定したrestoreの409/no-side-effectと記録rootへのrestore成功を追記。GET checkpointsとPOST revertのruntime test names/source linesも最新関数宣言へ更新し、221 operation ID一意、source blank/count mismatch/invalid referenceはすべて0。runtime statusは変えておらず、他219操作を再実行したわけではない。
- **Historical SHAのread-only検索:** `gh api repos/nemuio-o/createcode/actions/artifacts`で保持artifact 0、現在branchのActions run 0、checkpoint HEAD `886cf87f50fb63a19c8bd94523b3b9da82ca1fe4`のcheck-runs 0。確認できた成功runは親/基準コミット`e6159f6`と`78b3cc4`等で、checkpoint差分のtest-time source SHAを証明しない。GitHubから42件の古いSHAは復元不能。crosswalkの42行は明示Unknown、現在test status/dispositionも空欄0として扱う。P0 Desktop Not found blockerはID50/120/122/124。
- **次区間の開始計画 — ID50 + ID122:** (1)起動/初回利用に関係するfrontend route、desktop bootstrap、server connection/config、workspace creationと既存focused testsだけを特定する、(2)「環境検出→接続/auth→最初のworkspace→最初のsection」の実際の導線をコードと画面状態で追い、未提供と部分実装を分ける、(3)依存導入や権限変更は利用者の明示操作に限定し、cancel/failure/restartでも既存設定・credentialを壊さないacceptance contractを作る、(4)最小の阻害差分のみsynthetic fresh profileで修正・検証する。実データ/秘密情報を使わず、run/build開始前に小さな再現可能シナリオを作る。これは次段階の調査計画で、まだコード変更していない。
- **区間2ハーネスとbridge cleanup:** 既存`run-lifecycle.mjs` Chromium E2Eは完了POST 204、Go自然終了0、child停止、port閉鎖でPASS済み。今回のIAB runでも完了POST 204とGo自然終了0を確認。終了時にSSE上流を先に止めた順序でbridge stubが`ERR_HTTP_HEADERS_SENT`を出すことを実測し、送信済みresponseは再ヘッダーせずendするよう修正。`node --check scripts/ui-e2e/bridge-stub.mjs`と`node --test scripts/ui-e2e/bridge-stub.test.mjs` 1/1 PASS。notification runnerは構文のみで個別E2E未実施。Wails/主要journey全体の受け入れとは別。
- **221 API mapの読み直し:** 221/221 operation IDが一意でruntime statusはすべて`VERIFIED_SUCCESS`。これは記録済みの成功経路であり、拒否・失敗・応答喪失・重複/副作用経路の網羅ではない。source欄空0はprovenance整備で、全件のテスト再実行ではない。
- **実行順序（依存関係順）:**
  1. **区間5 crosswalk分類を閉じる:** 44候補のpath/hunk一覧とtest dispositionは `docs/archive/createcode-feature-diff-crosswalk-2026-11-05.csv` に記録済み。ID39/97はcurrent source manifestとfocused testsへ更新済み。42 historical PASSはGitHub artifact/run/check-runからtest-time SHAを復元できなかったため明示Unknownとし、current passに数えない。これでprovenance分類は閉じるが、136機能/221 APIの広い製品受け入れは後続区間に残る。
  2. **ID 39 checkpoint restoreのmulti-file境界:** synthetic API failure/recoveryとUI componentの500・response-loss no-replayは受け入れ済み。HTTP 500は相対path/OS原因を隠してsafe countsを返し、fresh previewが残件pathを示す。全件atomic化ではなくpartial recoveryを契約とする。残りの視覚操作とpackaged Wails acceptanceは区間6の同一候補artifactで受け入れる。
  3. **ID 50 + 122 setup/onboarding:** 新規利用者の検出から接続・最初のworkspaceまでを一つの導線で受け入れる。まずfrontend route/bootstrap/server config/workspace creationの関連範囲と既存testを絞り、実際の状態遷移を図示する。環境検出と利用者が明示する依存導入/権限付与を区別し、cancel/failure/restart後に設定や秘密情報を壊さない acceptance contractを作ってから、最小阻害差分をsynthetic fresh profileで実装・確認する。
  4. **ID 120 export/import/backup:** portable session JSON と full SQLite backup は別の契約として扱う。M8 `docs/archive/createcode-m8-restore-plan-2026-10.md` はライブDB直接置換を明示的な非目標とし、検証済みbackupを別workspace-relative DBへ安全にコピーし、`CREATECODE_DB=<dest>` で再起動して使う契約。Settingsの選択・検証・明示確認・別DB復元はAPI/bridge/React DOM/buildまで接続済み。portable session JSONの対応範囲、全テーブルの扱い、実OS再起動/Wailsでの別DB起動、browser file-picker、クラッシュ時一時ファイル回復を確認し、active DBのlive swapは追加しない。認証、workspace/reparse boundary、duplicate/replay、DB integrityはsynthetic dataで受け入れる。
  5. **ID 124 recovery UI:** unknown outcomeを自動再送せず、recovery APIが証明する分類/cleanupだけを表示する。利用者が選べる解決操作は仕様・既存永続状態から安全に定義できるものに限り、provider副作用が不明なRunを「再開」扱いにしない。
  6. **区間7 136機能・223 APIの実利用受け入れ:** 136行すべてと223 operationを、実装・成功・拒否・失敗・副作用の該当surfaceで確認する。既存statusやsource mapを合格の代用にせず、同一source/inputで条件不変のPASSだけを再利用する。未提供・部分・未確認は必要な実装と限定検証を追加し、Wails必須経路は最終native gateへ結び付ける。
  7. **Home 156画面受け入れ:** adapter経路監査は再実施せず、全156案の表示・主要操作・保存/再読込、responsive layoutのviewport別記憶、empty/loading/error/permission stateを実画面で確認する。端末内手入力19案はadapter済みと混ぜず、要求元と対応する製品経路を特定する。
  8. **区間6 packaged Wails最終受け入れ:** UI/機能変更を含む候補を固めた後にartifactをbuildし、同一artifactでComputer Useによる初回起動、接続、主要操作、設定保存/再起動、credential非永続化、DPAPI draft recovery、異常終了後のRun状態を実画面で確認する。これで変更前のartifact再buildを避ける。helperが阻害された場合はそのgateだけ未完了として、独立した作業を続ける。
  9. **区間8 利用者ガイド:** 上記の実利用合格手順だけを書く。未確認・環境依存の操作は制限として明記する。
  10. **区間9 最終統合監査:** 同じ候補SHA/artifactで136 feature、223 operation、安全境界、Home 156、主要journey、worktree差分、必要なRace範囲を照合する。差分が並行性コード/試験条件に及ぶ場合は関係するRaceだけ再実施し、古いpassの再利用根拠も記録する。Notionとrepoの現在位置を一致させ、全gateに証拠が揃った場合のみGoalを完了する。
- **再計画条件:** 区間5でID 39以外のP0 blockerが初回利用を阻害すると分かったら、その依存を先に解消する。ID 39のpartial recovery契約が合成データで受け入れられるまでは実データへrestoreしない。区間6は最終候補artifactに対して一度行い、helper利用不能ならbuildを繰り返さず独立作業を続ける。

## 2026-11-05 09:38 JST — ID50/122 implementation checkpoint (historical)

- **状態:** Goalは継続中、未達。ID50/122に初回利用の部分導線を実装したが、実画面・Wails受け入れや全機能受け入れには数えない。feature ledgerのbackend `Status`列は変更していない。
- **ID50:** Shellに既存の `GET /api/v1/setup` 検出結果を表示する。要求はsessionの`cwd`/`sessionID`に限定し、workspaceがない場合は問い合わせない。検出コマンドはShell入力欄が空のときだけ配置でき、入力済み内容があればボタンを無効化する。送信・インストールは自動化しない。
- **ID122:** disconnected状態でDesktopは既に起動済みのserverのclientであることを説明する。接続済みでHomeの初回refreshが完了し、sections/projects/sessions/runs/notices/approvalsが空のときに「既存projectを追加」「private sectionを作成」を提示する。Home customizationは残す。これはserver起動・provider設定wizardではない。
- **検証:** `npm test` 403/403 PASS（116.1s、最終`hasSections` predicateの明示化前）。最終差分適用後にID50/122 focused tests 5/5、`npm run check`、`npm run build`がPASS。ViteのHomeDashboard 543.03 kB chunk警告は残る。`git diff --check` PASS（既存LF/CRLF警告）。ブラウザー表示、実インストール、packaged Wailsは未確認。
- **歴史的PASSの再利用監査（source/test hunk照合）:** 44候補中、既存7件のmanifestに加えてID127/134のcurrent relevant source manifestを追加。37件をhunk/対象テスト単位で監査し、30件は記録された範囲に限り再利用可能（ID46は33/33が指定2ファイルの結果という推定を含む。ID52/73も記録済みテスト範囲のみ）。ID48/60/88/94/96/127/134は関連source/test変更または対象特定不足によりUnknown/再確認。全37件でhistorical test-time SHAが欠落し、日付だけ・実行時刻なしの記録もあるため、historical outcomeの再利用とcurrent feature acceptanceは別に扱う。再利用可能な記録を理由なく再実行しない。初回coarse path overlapはhunk一致の証明ではない。
- **台帳:** ID50/122のDesktop/Behavior evidenceとcurrent hunk/source manifestを記録。ID39/50/122はPARTIALのまま。current source manifestsはID39/50/62/70/82/97/122/127/134の9件。P0 48件の現在集計はDesktop Not found 1（ID124）、Desktop PARTIAL 28、API PARTIAL 19、Behavior PARTIAL 40。Home adapter 156/156とscreen acceptance 0/156は別。
- **差分範囲:** HEAD `886cf87f50fb63a19c8bd94523b3b9da82ca1fe4`、branch `fix/ui-empty-new-section-recovery-20261104`。`git status`はtracked変更29、untracked 11、staged 0。canonical baseline treeからのunionはtracked 138 + untracked 11 = 149 pathsで、inventoryを149 unique rowsに更新。旧111件のmanifest欠落は残るためpath単位の出自比較は行わない。
- **残作業・実行順（この一覧が以前の順序を更新する）:**
  1. **完了 — 37候補の歴史的テスト監査:** 30件は記録されたtest scopeで再利用し、7件（ID48/60/88/94/96/127/134）はUnknownまたはfocused recheckへ。ID46の再利用条件とID52/73の限定範囲をcrosswalkに記録済み。test-time SHA欠落だけでは一律に再実行しないが、未記録条件をCurrent acceptanceの証拠にも数えない。
  2. **完了 — ID50/122の部分的な隔離browser受け入れ:** user-owned `19148` tabは使わず、synthetic server/workspaceのCodex browserでfresh guide、project登録/遷移、private section選択、setup検出、Shell入力保持を確認。Desktop/BehaviorはPARTIALのまま。first task後のprivate workspace materialization、actual install、auth failure matrixとpackaged Wailsは後続gateに残す。
  3. **ID120 export/import/backup:** 既存のportable session JSON（session/message/attachment/comment/project association/trash）とfull SQLite backupを区別する。run ledgerはsession DBと同じSQLite DBを使用する。backup APIはDB copyとread-only verifyを提供するが、restore endpointは確認済みbackupを別fileへcopyするだけでlive DBを交換しない。Sessions and data UIにはfull SQLite download、選択backupのverify、明示確認つきの別DB restoreを接続済み。M8契約どおりactive DBは置換せず、別pathへ公開し`CREATECODE_DB=<dest>`と再起動で選択する。次はportable session JSONとbackupの範囲・Wails/OS再起動での実利用・file pickerを確認する。session JSONの完全性は必要範囲を明示し、未対応のevents/approvals/notifications/errors/run/global project metadataを「完全」と表示しない。認証・workspace境界・idempotency・rollback・復元後の全表整合をsynthetic dataで確認する。実ユーザーデータでの復元は行わない。
  4. **ID124 recovery UI:** `/api/v1/recovery` の分類と権限境界に合わせ、unknown outcomeを自動再送しない表示と手動解決経路を実装・確認する。response loss/duplicate/foreign workspaceを含め、証明できる状態だけ表示する。
  5. **136 feature / 223 API operation統合確認:** 既存証拠は関連コードと入力条件が不変のときだけ再利用する。認証、作業folder境界、重複実行、復旧、承認、主要操作を成功・拒否・失敗・副作用の該当surfaceで埋め、差分がある項目だけ実装と限定検証を行う。
  6. **Home 156 screen acceptance:** 156案の表示、主操作、保存/再読込、viewport別配置記憶、empty/loading/error/permission状態を実画面で確認する。adapter経路156/156は再調査せず、手入力19案も別区分のまま扱う。
  7. **packaged Windows Wails最終gate:** UI候補が固まった後にartifactを一度buildし、同一artifactで起動、接続、主要操作、credential非永続化、DPAPI draft recovery、異常終了/再起動を確認する。前回のComputer Use helperはkernel assets初期化で失敗しGUI未起動のため、helper再利用可否を先に確かめる。
  8. **利用者ガイド:** browser/Wailsで確認できた操作だけ記載し、server起動など別途必要な条件を明記する。
  9. **最終統合監査:** 同一source/artifactで136 feature、223 API、Home 156、安全境界、主要journey、Race対象、worktree差分とNotion記録を照合する。全gateに証拠がある場合だけGoalを完了する。
- **再計画条件:** Computer Useが利用できない場合はnative gateだけを阻害として残し、historical PASS照合とsynthetic API/DOM・台帳作業を続ける。P0のデータ保護またはunknown-run安全性で新しい阻害が見つかった場合は、依存する実ユーザーデータ検証より先に解消する。

## ID120 backup/restore — historical feature-acceptance checkpoint (through 16:42 JST; superseded by the 17:11 JST update below)

- 記録時刻: 2026-11-05 12:38 JST
- 状態: In progress。ID120はexport/verify済みだがlive restore未実装。37件の歴史的テスト候補はsource/test hunk監査済みで、30件は記録範囲に限り再利用、7件（ID48/60/88/94/96/127/134）はUnknownまたはfocused recheck待ち。ID46は33/33が対象2ファイルという推定を含む。37件すべてtest-time source SHA欠落。crosswalkは44行・ID重複なし、current source manifestは10/44行でID120は14ファイル、10件すべてのsource digestを現在の内容から更新。歴史的PASSは記録範囲だけに再利用し、現行feature acceptanceやテスト時SHAの証明にはしない。
- 作業ツリー照合: HEAD `886cf87f50fb63a19c8bd94523b3b9da82ca1fe4`、branch `fix/ui-empty-new-section-recovery-20261104`。現在のGit statusは38 tracked modified +14 untracked、staged 0。baseline-to-worktree unionは141 tracked +14 untracked =155 paths。inventoryは不足6 pathsを追加して155 unique rowsに一致。
- ID120で実装済み: admin専用 `GET /api/v1/backup/export` が整合性確認済みのfull SQLite snapshotをSHA-256付きでstreamする。Settings > Sessions and dataから全DB backupをダウンロードできる。さらにファイル選択後、ユーザーが明示的にVerifyを押した場合のみ、admin専用 `POST /api/v1/backup/verify-upload` へSQLite backupをstreamし、2 GiB上限、MIME検査、integrity check、SHA-256を適用する。検証後はサーバー上の一時ファイルを削除し、復元やデータ変更はしない。
- ID120の検証記録: サーバーのupload検証は有効SQLite/hash、invalid file/non-admin、MIME/size上限のfocused testsを実施。export/verify/restore regression、admin scope、OpenAPI syncを含むfocused Go testsは前記実装時にPASS。Desktop bridgeはexport/verify streaming・auth・error・method・queryの5 tests、SessionManagement React tests 5/5、`npm run check` が前記実装時にPASS。OpenAPIは180 paths / 223 operations、test mapも223 rows。今回 `go test ./internal/session -count=1` が23.359sでPASSし、synthetic DBのsession/message/Run置換、別rollback snapshotの有効性、validation failure後の旧DB復旧、invalid inputの無副作用を確認。対象は`internal/session/restore_database.go`と`restore_database_test.go`のSQLite層だけで、製品endpoint、server同時実行停止、全アプリmigration、process crash時の安全性を証明しない。今回API/Desktop/browser/Wails product testsは未実行。`git diff --check`はPASS（既存LF→CRLF警告）。browserのファイル選択・download、packaged Wailsは未確認。
- 16:42 JST時点で未実装: 選択済みbackupを製品UIから別DB destinationへbinary restoreする経路。live DBへの直接置換はM8の明示的な非目標であり、現行 `POST /api/v1/restore` の旧path modeは別destinationへcopyする。upload verify endpointは一時検証後に削除する。portable session JSONはsession/message/attachment/comment/project association/trashを含むがevents/approvals/notifications/errors/run ledger/global project metadataを含まない。full SQLite snapshotにもworkspace参照filesや別保存のdesktop preferencesは含まれない。
- 製品統合の安全性は未達: `session.Store`とRun ledgerは同一DBを共有し、DBには`api_tokens`、approvals、notifications、errors、events、idempotency、run/lease/tool-intent等がある。snapshot replacementは全表を置換するため、session migrationだけでは足りず、古いAPI token状態の復活やidempotency巻戻しも扱う必要がある。今回のhelperはcallerにexclusive maintenance gateを要求するが、serveCmdにHTTP/background/external CLIをまとめて排他するgate、DB reopen/hot-swap、crash recovery journalはなく、helper自体も製品routeから未接続。既存`POST /api/v1/restore`は別destinationへのcopyである。
- ID120の復元はGoal区間5の136機能/API operation受け入れで扱う。storage helperのfocused testはsynthetic DBで一度PASSしており、helperまたは入力が変わらない限り再実行しない。
- 16:42 JST時点では選択backupから別DBへ復元するbinary product route/UIが未接続だった。17:11 JSTに別DB向けbinary route/UIを追加した。active DBの直接置換、hot reopen、crash journalはM8非目標のため実装していない。実OS process restartとpackaged Wailsは未確認。旧区間5/9の進行位置と順序は廃止し、現在位置は文末の単一markerで管理する。
- ID120 helperの確認はstorage-layer / synthetic DBの範囲に限定し、製品復元の受け入れとは区別する。
## 2026-11-05 10:14 JST — ID122 first-run guide browser acceptance (partial)

- **原因:** `HomeDashboard` はHome表示項目の設定 `uiSettings.homeSections`（標準値 `tasks/projects/news`）を、実際のワークスペースセクション有無を表す `hasSections` に渡していた。そのため新規接続のHomeでも条件が常に偽となり、first-run guideが表示されなかった。隔離browserではserver connected・section 0・project 0の状態なのに通常dashboardが表示され、再現した。
- **修正:** `HomeDashboard` propsを `homeSections` と `hasWorkspaceSections` に分け、後者は保存済みsessionまたは開いているNew section tabから計算する。layout設定をworkspace実データと混同しない。変更は既存dirtyの `desktop/frontend/src/App.tsx` と `desktop/frontend/src/features/home/HomeDashboard.tsx` 内に限定し、他の差分は保持。
- **検証:** `npx tsx --test src/features/home/FirstRunGuide.test.tsx` 2/2 PASS、ID50の`EnvironmentSetupPanel.test.tsx`と合わせてfocused tests 5/5 PASS、`npm run check` PASS。隔離した合成API・bridge経由のCodex browserでfresh connected Homeに「Choose where to work」が表示されることを確認。「Add existing project」から一時フォルダー `C:\Users\dev\AppData\Local\Temp\createcode-goal-stage5-20261105\workspace` を登録し、project viewへの遷移とsidebar登録を確認。合成projectを一覧から除外後、「Create a private section」を押すとNew section tabが開くことを確認。taskは送信せず、private workspace作成とprovider呼び出しは発生していない。project用一時フォルダーは保持。通常ユーザーデータ・user-owned `19148` tabは不使用。
- **受け入れ範囲:** ID122のfresh guide、既存folder登録/遷移、private-section選択後のNew section tab表示を隔離browserで確認。first task送信後のprivate workspace materialization、ID50 setup UI、ID39部分失敗の画面操作、packaged Wailsは未確認。ID50/122はPARTIALのまま、Home 156 screen acceptanceは0/156のまま。
- **次の一手:** 区間5の既存順を維持し、隔離browserでID39 partial-failureとID50 setup検出/入力保持を確認する。その後ID120 export/import/backup、ID124 recovery UI、136/221の条件付き差分、Home 156、候補が固まってからpackaged Wailsへ進む。

## 2026-11-05 区間4完了: transport復旧とSSE再同期

- 区間4の既存Playwright evidenceは再利用した。同一sessionの接続、Run、approval allow/deny、Diff、cancel、response-loss後の明示retry、workspace mismatch 409、401/403/503 recovery、SSE gap replayは `scripts/ui-e2e/run-lifecycle.mjs` のPASS記録にある。
- 変更済み `App.tsx` のoffline→online復帰を確認するため、`desktop/frontend/src/newSectionApp.test.tsx` のtransport-loss fixtureに同一mountの回復assertを追加した。`npx tsx --test --test-concurrency=1 --test-name-pattern='total API transport loss|an SSE reconnect keeps the stream cursor' src/newSectionApp.test.tsx` は2/2 PASS（5.861秒）。同じUIで再probe後にServer connectedへ戻りoffline警告が消える。SSE reconnectはstream cursorを保ち、historyからmissed eventとnoticeを回復する。新Sessionやprompt POSTなし。
- 検証はjsdom、mocked transport、mocked EventSource。実API process restartとpackaged Wailsを検証した証拠にはしない。crosswalk ID134は現行UI codeのfocused evidenceを記録したがfeature全体はPARTIALのまま。
- Phase 2 normal/failure E2EとPhase 3 auth/boundary/idempotency/recovery/approval current-worktree evidenceを再利用。ユーザーの19148 tab、既存データ、外部providerは不使用。

## ID121 runtime settings editor — implementation and evidence (2026-11-05)

- **実装した差分:** ID121はT20でGUIが「後続段階」とされたまま実行時設定エディタに接続されていなかった。Settings > Models and providersに `model`、`base_url`、`budget.tokens`、`budget.steps`、`serve.max_concurrency`だけを編集する折りたたみ式エディタを実装。GET/PUT `/api/v1/settings` を接続し、管理者権限、ファイルETag/If-Match、allowlist、入力検証、既存コメント・他キー保持、プロセス内直列化とOSファイルロック、同一ディレクトリのatomic replaceを追加。資格情報・profile/auth・`dev.command`・`env.*`・外部ディレクトリは汎用編集対象外。環境/project/profile優先順位を保持。接続先の資格情報を伏せ、変更は確認を求める。環境等による上書きと最大同時実行数の再起動条件を表示。応答不明・ETag conflict時は再読込を要求し、書込みを自動再送しない。
- **局所検証:** focused config/API tests PASS。設定ファイル競合のfocused Go testsはRace PASS。APIのadmin拒否、If-Match必須/古いETag、secret redaction、未許可キーとcredential-bearing URL拒否、許可設定の反映、環境上書き維持を確認。ModelsOverview React tests 7/7、`npm run check`、`npm run build` PASS。OpenAPI生成は180 paths / 224 operations。buildは既存HomeDashboard chunk >500 kBの警告を出した。全cmd/createcode suite、別プロセス間file-lock競合、isolated browser visual、実provider、user DB、Wailsは未確認。
- **台帳・API範囲:** API mapは224件でOpenAPI 224 operationとmethod/pathで一致し、IDとkey重複なし。221件のrequested baselineに、ID120のbackup 2 routeとID121 `PUT /api/v1/settings` が加わった。新PUTのmap sourceは実PUT要求を含む `cmd/createcode/serve_settings_test.go:98`。全224行の `VERIFIED_SUCCESS` は記録済みの成功経路statusであり、安全境界・失敗・side-effect全体を再検証した意味ではない。136 feature rowsとHome adapter 156/156は維持し、adapterは再監査していない。
- **クロスウォーク:** 44 rowsを維持しID121に現行hunk・13-file source manifest・current SHAとnamed testsを追記。ID121のbackend `Status=implemented` は変更していない。共通source変更により既存manifest 10行のcurrent-file digestを更新した。これらのdigest更新は実行済みtest範囲を拡大せず、historical test-time SHAの欠落も補わない。

## 2026-11-05 18:38 JST — Recovery empty-state contract reproduced and fixed

- **原因を再現:** 新規の隔離DB・認証tokenで標準 createcode serve を起動し、GET /api/v1/recovery を一度だけ実行。HTTP 200だがbodyは {"items":null}。RecoveryPanelは Array.isArray(response.items) を要求するため、空件数でも Recovery status could not be loaded になる。serveCmd は起動時に run.New(st.DB()) を必ず呼ぶため、通常serveでledgerが無いという以前の仮説は誤り。根本原因は空の ListUnknown がnil sliceを返し、JSON null にserializeされること。
- **修正・検証:** handleRecovery がnil resultを []run.Unknown{} に正規化。GET専用 TestRecoveryEndpointReturnsEmptyArrayWhenNoUnknownRuns を追加し、go test ./cmd/createcode -run '^TestRecoveryEndpointReturnsEmptyArrayWhenNoUnknownRuns$' -count=1 PASS (0.422s)。reconcile POST、実provider、既存DBは不使用。隔離serverを停止。
- **現在の未確認範囲:** Synthetic SQLiteを使う別Go test-server processのhard-kill/restart後にGET recoveryがpersisted interrupted_unknown Runを返し、same-key retryでもfake side-effectが1回のままというfocused testはPASS。RecoveryPanelの実API再接続/再起動後表示、production binary、packaged Wails、power-loss/crash cleanupは未確認でID124はPARTIAL。current digest 836c0d5ec54724dadd035b178b932d15c7901fd073106fd8c03fa76158ceec74はcrosswalkに記録済み。GET empty-list regressionもPASS。
- **追加した診断データ:** C:\Users\dev\AppData\Local\Temp\createcode-recovery-diagnostic-20261105-1828 に合成DB/configを保持。server processは停止しport 18253は使っていない。自動安全レビューが前の一時directoryへの Remove-Item -Recurse を拒否したため、temp cleanupは再試行しない。
- **作業ツリー更新:** 修正後は49 tracked modified +20 untracked =69 dirty paths。inventory 164 rowsに重複・欠落なく69件すべて含まれ、staged 0。port 18253は停止済み。

## 2026-11-06 04:10 JST — Wails packaged gate preparation

- `desktop` Windows build succeeded with Go 1.27: `%TEMP%\cc-wails-gate-20261106\createcode.exe` (21,146,112 bytes). This proves compile/link only; it was not launched and no native UI, connection, DPAPI, WebView2, or OS restart behavior is verified.
- Wails v3 defaults WebView2 data to `%APPDATA%\CreateCode`. Added `CREATECODE_WEBVIEW_USER_DATA` as an opt-in override in `desktop/main.go`, preserving the normal default. `CREATECODE_DB`, `CREATECODE_USER_CONFIG`, `CREATECODE_SERVE_TOKEN`, `LOCALAPPDATA`, and `APPDATA` can isolate the synthetic server, draft storage, and WebView2 profile for the one native gate.
- A first server-start attempt omitted the per-process environment and opened the default `~\.createcode\createcode.db`; its last-write time matched the attempt. The process exited immediately because no API token was configured. No connection, request, run, provider call, or direct data mutation was performed by the agent, but startup migrations may have touched the database; without a pre-run snapshot the migration effect is unverified. The agent did not restore, modify, or delete that file. Subsequent server process used `%TEMP%\cc-wails-gate-20261106\profile\server.sqlite` and a synthetic token, returned expected 401 from unauthenticated `/health`, and was stopped after the test prep.
- Computer Use policy requires action-time confirmation before launching this locally built, unrecognized executable. Native Wails start/connection is therefore pending explicit confirmation. After authorization, run it only with temporary `APPDATA`, `LOCALAPPDATA`, `CREATECODE_WEBVIEW_USER_DATA`, loopback URL and synthetic token; then continue the single planned native gate. Keep the build and synthetic database as diagnostics; do not clean the temp directory.
## 次の小区間計画 — ID50/122 private first task + setup検出（2026-11-06 04:25 JST）

**目的:** 既存のfirst-run guide表示、ボタン、EnvironmentSetupPanel単体testsは再実行せず、接続済みfresh Homeからprivate sectionを選び、最初のpromptがtemporary workspaceで一度だけ受理され、後からsetup検出commandをShellにstageしても実行されない製品UI/API経路を合成環境で確認する。

1. **隔離構成:** 既存 `TestDesktopBrowserHarness` の専用temp SQLite/API、server管理private-workspace root、決定的local fake runnerを使う。独立Chromium/Vite/bridgeでユーザー19148 tab、通常DB、実provider、既存workspaceを使わない。初期Home一覧GETのみbrowser側で空fixtureにし、APIの認証・POST・session owner処理は実serverへ通す。
2. **初回案内:** 接続状態がreadyのときにだけfirst-run guideが表示されること、private section選択でprivate composerへ遷移することを画面で確認。customizationを開かず、existing-folder flowや以前PASS済み案内button testsは再実行しない。
3. **first task:** 合成promptを一度送る。`POST /sessions` が `workspaceType=temporary` と一意なIdempotency-Keyを持ち、返るsession ID/CWDがserver-owned temporary root配下であること、directoryが存在しowner mappingが同じsessionに固定されることを照合する。続く `POST /prompt` は一回、同じsession/CWDに限り、fake runnerだけで完了することをAPI・画面・request traceで確認する。認証拒否・owner boundary・idempotencyの既存PASSは再実行しない。
4. **setup detection:** 合成temporary workspaceに検出用 `package.json` をAPI経由で作る。作成したsessionのShellを開き、`GET /setup` が同じsession/CWDへだけread-only要求され、npm install候補が表示されることを確認。Shellがない状態では提案をstageできないため、`New shell`を明示操作して一つのterminalを作成する。続いてUse in shellで入力欄にstageし、`/terminals/{id}/input` POSTが0件、package install markerが作られないことを確認。
5. **失敗時の境界:** API/ブラウザー応答を失うときは同じ操作を自動再送しないことを監視する。再送が必要な状況を意図的に作らず、成功経路のsession/prompt/terminal-create/input POST数が各1/1/1/0であることを合格条件にする。副作用が不明ならread-only API GET/SQLite/markerを先に照合する。
6. **検証:** 追加のisolated Chromium E2Eを1回実行し、Go harness exit 0、Node exit 0、画面文言、API request trace、session owner/path、Run terminal state、marker、page errorsを記録する。失敗時は原因段だけ修正して対象E2Eを再実行。ID50/122の既存単体/API evidence、Race/full suitesは再実行しない。
7. **同期:** 合格範囲だけID50/122 trace/crosswalkへ記録し、feature全体はnative Wails未確認のためPARTIALを維持。worktree inventoryとlocal plan、Notionのcurrent markerを同期。Wails native起動は別途明示確認後に一度だけ実施する。

**順序:** 先にこの区間のcurrent hunk/fixtureの重複有無を確認してからscriptを作る。これが終われば、次の必要な統合作業は確認待ちのWindows Wails gate。既に実行したID50/122のcomponent tests・isolated Shell/initial guide flowは再実行しない。
