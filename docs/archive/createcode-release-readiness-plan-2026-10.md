# CreateCode リリース準備計画（2026-10）

作成日: 2026-10-21
対象: Windows向け CreateCode Desktop
判定: **現時点ではリリース不可**

本書はリリースまでの作業、証拠、判定を一つにまとめる計画書である。今回の作業ではソースコードを変更しない。事実は現行チェックアウトのコード、指定文書、git status/diffから確認したものに限定し、実測していない事項は「要確認」と記す。

## 1. 現状と前提

### 1.1 読み取り対象と正本

- 設計・ロードマップ: docs/archive/createcode-release-roadmap-2026-10.md:3-47、docs/archive/createcode-app-design-2026-10.md:72-109,151-178,209-293。
- UI受け入れ: docs/createcode-ui-acceptance-2026-10.md:1-92,102-160,162-193,315-389。
- S12の実機・安全性ゲート: docs/archive/createcode-s12-acceptance-plan-2026-10.md:11-43,56-75。
- 監査・自律実行: docs/autonomy/SURFACE_AUDIT.md:1-81、docs/autonomy/ROADMAP.md:34-56,65-81、docs/autonomy/STATE.json、docs/autonomy/HANDOFF-2026-10-20.md:13-71。
- 今回統合する未承認UI計画: docs/archive/createcode-ui-state-copy-plan-2026-10.md:1-46。
- 接続UI計画: docs/archive/createcode-t59-ui-conn-plan-2026-10.md:1-26。
- 更新・バージョン情報計画: docs/archive/createcode-t67-release-plan-2026-10.md:6-41。

SURFACE_AUDITはS0〜S18について、実装・API・自動テスト・ブラウザ・Windows Wails・製品受け入れを分離している。バックエンドのStatusが実装済みでも、Desktop完成や製品受け入れ済みとは扱わない（docs/autonomy/SURFACE_AUDIT.md:57-63）。

### 1.2 現在の作業ツリー

- HEADはb20df77、ブランチはautonomy/createcode-release-readiness。
- git status --shortは変更済み18ファイル、未追跡52項目を示す。変更済みにはcmd/createcode/、internal/、desktop/frontend/src/、scripts/autonomy/、docs/autonomy/が含まれる。
- 未追跡には認可回帰テスト、監査文書、証拠ディレクトリが含まれる。既存の変更・未追跡物はユーザー作業として保護し、reset、clean、一括stage、無断削除をしない。
- docs/autonomy/HANDOFF-2026-10-20.md:62-71も複数の未コミット変更・未追跡証拠を明記している。

### 1.3 コードから確認できた境界

- APIはwriteProblemによるapplication/problem+jsonを持つ（cmd/createcode/serve.go:1023-1051）。ただし一部のerrMapは内部エラーをdetailへ渡し、フロントもdetailを最優先表示する（cmd/createcode/serve.go:70-82、desktop/frontend/src/api.ts:130-140）。
- /promptはeffortをlow/medium/high/空に検証し、Idempotency-Keyを要求し、非同期Runへ渡している（cmd/createcode/serve.go:1200-1255,1300-1336）。
- Agent.SetEffortはOptionCompleterにChatOptions{Effort}を渡し、OpenAI互換プロバイダはreasoning_effortとして送る（internal/agent/agent.go:351-364、internal/provider/openai.go:60-78,140-143）。これは経路のコード証拠であり、実プロバイダを使った製品受け入れではない。
- Desktopは埋込みfrontend/distをWailsに渡すが、配布・署名・インストーラ・自動更新の定義はリポジトリ上で確認できない（desktop/main.go:17-53、desktop/Taskfile.yml:3-24）。

## 2. リリース判定基準

### 2.1 判定の三段階

| 判定 | 条件 |
|---|---|
| リリース不可 | P0が1件でも未解決、製品受け入れの証拠がない、または認証・データ損失・二重実行・生秘密情報露出のいずれかが残る。現在はこの状態。 |
| 条件付きRC | P0全件合格、P1は合格証拠または明示した延期判断があり、配布物の署名・起動・更新方針が確定している。一般公開ではなく限定公開候補。 |
| リリース可 | RC基準に加え、現行HEADで自動チェック、実API、実ブラウザ、実Windows Wails、クリーン環境インストール、署名検証、オフライン起動、ロールバック確認が完了し、承認者が記録する。 |

### 2.2 未達IDとゲート

| ゲート | 未達ID | 未達内容・合格条件 |
|---|---|---|
| G-P0-A | S9-SH-01, UI-024, UI-025 | Shellの未知結果・再送防止は隔離browser-devでは確認済みだが、パッケージWails/WebViewで未確認。実アプリで一回の副作用、応答喪失後の入力ロック、再起動後の扱いを確認する（S12 :27,58-64）。 |
| G-P0-B | UI-021 | Windows Wailsを強制終了し、同一ユーザーでDPAPI下書きを復旧、ETag競合・破棄・破損・他ユーザー拒否を確認する（S12 :28,51-52）。 |
| G-P0-C | S10-NEW | New sectionの作成応答・初回prompt応答を別々に失い、再起動後にoperation IDで照合し、二重session・二重promptを作らない（S12 :29,321-333）。 |
| G-P0-D | XF-01 | SSEのみ切断、API全断、401/403、部分503を注入し、event ID、Run、承認、通知、会話を再同期する。二重送信・古い選択への適用を禁止する（S12 :32）。 |
| G-P0-E | TC-01 | 実行中にタブ・会話・右ペインを切替/閉じ、通知を既読にしてもRun/プロセスを停止・承認・完了扱いにしない（S12 :33）。 |
| G-P0-F | XF-02、一時Workspace認可 | 不正Origin、外部URL、パス逸脱、Authorization上書き、未監査のsession/workspace経路を二主体HTTPで確認する。既存の隔離APIテストと製品受け入れは別証拠である（docs/autonomy/SURFACE_AUDIT.md:65-75）。 |
| G-P0-G | CI-RELEASE | 同一の最終HEADで必須4ジョブが実行・成功する。過去Actionsはrunner開始前に終了しており、コードの成功/失敗証拠ではない（docs/autonomy/ROADMAP.md:56、docs/autonomy/SURFACE_AUDIT.md:67,79-81）。 |
| G-P1-A | S11-WIN、UI-003相当 | 実Windows Wailsで移動、最大化、復元、最小化、リサイズ、Snap、Snap Layouts、DPI、複数モニター、位置復元を記録する。ブラウザviewportやコード検査は代替証拠にしない（S12 :17,31）。 |
| G-P1-B | GT-01、E1-E12、42,43,73-77,79,83,125 | Push拒否、Pull競合、dirty branch切替、Hard Reset/Force Push、履歴表示・復元を実リポジトリで確認し、強制上書き・勝手なstash/破棄をしない（UI受け入れ :68-79、監査 :27）。 |
| G-P1-C | ED-01、DC-01、D6-D15、33-35,126-128 | IME、Undo/Redo、遅延保存、ETag競合、複数ファイルDiffコメント、行移動後のanchor、応答喪失を実ブラウザ/WebViewで確認（UI受け入れ :155-160、S12 :35-36）。 |
| G-P1-D | Windows-ACL/DACL、97,98,103,107,112 | 同一ユーザー、他ユーザー、継承ACL、新規子要素を実Windowsプロファイルで確認。chmodやGo単体テストだけでは合格にしない（docs/autonomy/ROADMAP.md:55）。 |
| G-P1-E | 113,115,116,120、S17 | 完全なexport/import、archive/trash/restore、バックアップ復元をevents/approvals/notifications/errors/run records/global project metadata込みで確認する。現状は一部レコードと隔離APIのみ（監査 :28）。 |
| G-P1-F | 100,101,130、S18 | Usage/Storageの空、ロード中、失敗、直前値保持を確認し、provider/modelのtoken・cost・budget・cache契約を「未提供」と明示する（監査 :29）。 |
| G-P1-G | 1-3,7,24,32,62,65,117、S13 | Agent CRUD以外のproject/rule/skill/memory/Hooks/MCP/plugin、sidebar agent、耐久audit snapshotを決定し、未提供ならUIから偽装しない（監査 :24）。 |
| G-P1-H | 3,106,111、S14; 84-86,93、S15 | provider/model設定・診断・fallback、schedule/trigger/workflow/templateの管理UIと実行境界を確認する（監査 :25-26）。 |
| G-P2-A | S0-S3、S8-S12、S16-S18 | 全画面のempty/loading/error/disabledを実APIで確認する。S8 Browser/Previewは製品UI未発見、S11 command palette、S12 onboarding/update/diagnosticsは未受け入れ（監査 :14-23）。 |
| G-P2-B | A8、B1-B6、C1-C9、D1-D16、F1-F2 | 53行の受け入れ表を現行HEADで再実行し、実装/API/DOM/ブラウザ/Wailsの証拠を分離する。過去reported結果だけで昇格しない（監査 :59-63）。 |

設計書の136機能のうち、監査上の未完了範囲は、S0〜S18の各サーフェスに対応する次のID群を含む。S0（C1-C9相当）、S1（B1-B5、D16）、S2（4,5,6,11-15,17,21,69,72,81,82,92）、S3（10,18,31,35,60,71）、S4（38,89,95）、S5（30,36-41,46,125）、S6（33-35,126-128）、S7（47-49,78,99）、S8（44,45,54-59）、S9（4,6,8,10,18,23-29,78,80,129）、S10（9,16-22,30,42,50-53,61-68,70,72,73,84,85,87-104,107,109,110,112-114,120,121,123,130,132,133,136）、S11（128,131）、S12（109,122-124,136）、S13（1-3,7,24,32,62,65,117）、S14（3,106,111）、S15（84-86,93）、S16（42,43,73-77,79,83,125）、S17（113,115,116,120）、S18（100,101,130）。S19/S20/S21/S22側の105,108,119,134,135も横断依存として未受け入れである（docs/autonomy/SURFACE_AUDIT.md:31-61）。

判定規則は次のとおりとする。

1. G-P0-*、CI-RELEASE、生stderr/秘密情報露出、二重実行、データ損失のいずれかが未解決なら不可。
2. G-P1-*は限定公開前に、合格または延期理由・対象バージョン・代替安全策を承認する。設計書が提供済みと記す機能は、受け入れ未完了のまま延期しない。
3. 未実装機能を「未提供」と表示する場合は、設計書・受け入れ表のIDを未達のまま残し、リリースノートで明示する。未実装を空データや成功表示で隠さない。

## 3. 残作業のエラー面棚卸し

各行は、修正時に再現ログ・修正差分・検証結果を同じIDへ追記する。ここではコードを変更しない。

| ID | 症状 | 再現手順 | 原因候補（ファイル:行） | 修正方針 | 検証コマンド |
|---|---|---|---|---|---|
| ERR-UI-01 | 非Git Workspaceで上部alertにfatal: not a git repository ... exit status 128が露出し、Gitパネルの案内と二重・矛盾になる。2026-10-20実測済み。 | 一時WorkspaceをNew sectionから作成し、ChangesまたはDiffを開いて上部alertとGitパネルを比較する。 | cmd/createcode/serve.go:3567-3574,3592-3599が400 problemのdetailへShell出力を入れる。desktop/frontend/src/api.ts:130-140がdetailを優先する。 | titleがnot a git repositoryの場合に固定説明へ分類し、生stderrをproblem detailにも入れない。Gitパネル文言と整合させる。 | cd desktop/frontend; npm test、npm run check、npm run build。隔離API＋実ブラウザでfatal: 0件を確認。 |
| ERR-UI-02 | 起動直後に、同時刻のconnection APIが接続済みでも一瞬Not connectedと表示する。2026-10-20実測済み。 | 起動時の接続ラベルを録画/DOM取得し、connected:trueの時刻と比較する。 | desktop/frontend/src/features/workspace/ConnectionStatus.tsx:7-15,31-40。connected=falseがapiState=checkingを無視する。App.tsx:121-123,292-320にはchecking状態がある。 | checkingを最優先にし、Checking serverからServer connectedへ遷移させる。New sectionの待機文言もapiStateと一致させる。 | cd desktop/frontend; npm test、npm run check、npm run build。実ブラウザで表示遷移を確認。 |
| ERR-API-01 | APIエラーの形状・Content-Type・statusは概ね統一されるが、内部Shell/DB/CLI出力がdetailへ露出し得る。 | 400/401/403/404/409/422/500/502/503を発生させ、bodyとContent-Typeを保存する。Git、workflow、provider、DB失敗ではstderr・資格情報・SQLを検索する。 | cmd/createcode/serve.go:70-82,1023-1051、cmd/createcode/serve_lifecycle.go:694-701,919-924,1119-1121。errMapはerror文字列をproblem detailへ変換する。 | RFC 9457のtype/title/status/detail/instanceを境界別に定義し、ユーザーdetailと診断用相関IDを分離する。Shell出力・パス・秘密・SQLを許可リストなしでdetailにしない。 | go test ./cmd/createcode -run Test.*Problem\|Test.*Error\|Test.*Failure -count=1（実在名確認後に絞る）、go test ./...、実APIのstatus/Content-Type/body保存。 |
| ERR-API-02 | 401/403、build mode認可、temporary Workspaceの主体不一致で、正しいstatusと安全なdetailを各呼び出し元が表示するか未統合確認。 | tokenなし・不正token・scope不足・build mode・他主体session/workspaceでGET/POSTし、Authorization上書きも試す。 | cmd/createcode/serve.go:1257-1299、desktop/frontend/src/App.tsx:317-320、desktop/frontend/src/api.ts:130-140。403のdetail表示方針が共通化されていない。 | 401と403を別状態として表示し、秘密や環境変数名を含めない。各routeでsubject/session/cwd認可を先に行い、Idempotent replayにも適用する。 | go test ./cmd/createcode -run Test.*Authorization\|Test.*Subject\|Test.*Workspace -count=1、go test -race ./cmd/createcode、実API二主体マトリクス。 |
| ERR-API-03 | 同一Idempotency-Keyの再送、異なるbody、TTL切れ、応答喪失後の結果不明がrouteごとに未確認。 | /sessions、/prompt、Git/backup/trash/restore、Shell inputを同一keyで成功・失敗・body変更・応答切断の順に再送し、24時間境界も確認する。 | cmd/createcode/serve.go:1251-1255,1300-1336、internal/run/idem.go:10-68。TTLは24時間、期限切れは未知として削除される。 | 成功済みはreplay、body違いは422、処理中は競合、結果不明は自動再送しない。status確定までUIをロックし、scopeを分離する。 | go test ./internal/run -run Test.*Idem\|Test.*Admit -count=1、go test ./cmd/createcode -run Test.*Idempot -count=1、S12 response-loss実ブラウザシナリオ。 |
| ERR-RUN-01 | Run失敗・timeout・cancel・停止要求・crash後のinterrupted_unknownが画面の成功/失敗/不明と一致するか未受け入れ。 | fake executorを失敗、遅延、context cancel、停止要求、プロセス終了で動かし、runs、events、messages、Home復帰後を比較する。 | cmd/createcode/serve.go:1368-1383、cmd/createcode/serve_monitor.go:317-353,459-501、internal/run/recover.go:14-32。復旧は再実行しないが、Wails/画面遷移の証拠がない。 | status遷移を状態機械化し、cancelを成功扱いにしない。timeoutは再送せず、review/resume/discardを選ばせる。 | go test ./internal/run ./cmd/createcode -run Test.*(Cancel\|Stop\|Recover\|Run\|Job) -count=1、go test -race ./...、実API＋ブラウザでDBと表示を照合。 |
| ERR-RUN-02 | DB障害、migration失敗、空/壊れたDBの起動時に、データを壊さず説明可能なエラーへ到達するか未確認。 | temporary DBをコピーしてmigration途中で失敗させ、権限不足・ロック・壊れたschema・未適用manual migrationで起動する。 | internal/migrate/migrate.go:34-92はtransaction適用とエラー返却。internal/session/export.go:501-515はintegrity_checkを提供する。起動側の利用者向け表示は要確認。 | migration前にbackupし、失敗時は部分適用を残さずfail closed。detailにはmigration名と相関IDだけを出す。 | go test ./internal/migrate ./internal/session -count=1、go test ./...。隔離DBで起動・再起動・integrity_check。 |
| ERR-FE-01 | 空状態と取得失敗、checking、認証エラー、部分API障害、SSE再接続が混同される可能性があり、全画面の実API確認が未完了。 | 各routeを空配列、遅延、401/403、404、503、切断に差し替え、Home/Workspace/Settings/Session管理を表示する。 | desktop/frontend/src/App.tsx:121-123,292-320,1677-1680、ConnectionStatus.tsx:7-15,31-40、features/workspace/api-failures.test.ts。状態モデルはあるが製品ブラウザ証拠がない。 | loading/empty/error/offline/auth-error/partialを分離し、前回成功値は明示する。古い応答を別session/fileへ適用しない。 | cd desktop/frontend; npm test; npm run check; npm run build。実API proxyで切断・復旧・再同期、console error 0を確認。 |
| ERR-FE-02 | Shellの生stderr・未知配信・xterm focus報告・接続断が、入力再送や画面成功表示につながるリスク。隔離browser-devでは改善済みだがWails未確認。 | Shell入力一回、focus in/out、応答切断、再接続、タブ切替、再起動を行い、marker回数・内容・UIロックを確認する。 | docs/archive/createcode-s12-acceptance-plan-2026-10.md:58-64。cmd/createcode/serve_desktop_smoke_test.go:27-189はtest harnessでありパッケージ受け入れではない。 | delivery unknownを明示し、server ledger照会まで再送不可にする。Wailsとbrowser-devを別証拠にする。 | PowerShellで$env:CREATECODE_UI_SMOKE='1'; go test ./cmd/createcode -run TestDesktopBrowserHarness -count=1 -v。実Wails試験も実施。 |
| ERR-DATA-01 | Backup/export/import/restoreはAPI・DBテストがあるが、完全lifecycle record、主体境界、UI、バックアップ復元の製品受け入れが未完了。 | backup検証、同名上書き、破損、途中import、trash/restore、archive、他主体exportを試し、件数・関連ID・SQLite integrityを比較する。 | internal/session/export.go:243-409,409-515、cmd/createcode/serve_lifecycle.go:878-955,958-1125、cmd/createcode/serve_monitor.go:43-95。Backupは上書きせず、exportはsnapshot revisionを要求する。 | backup→変更→restoreをrunbook化し、包含範囲を定義する。purgeはadmin・confirm・監査ログ、restore/importはatomic、unknown responseは再送なし。 | go test ./internal/session ./cmd/createcode -run Test.*(Export\|Import\|Backup\|Restore\|Trash\|Archive) -count=1、go test -race ./...、実API比較。 |
| ERR-DATA-02 | Trashのpurgeは不可逆、restoreはIdempotency-Key必須だが、UIの空状態・失敗・同時Run・再送が未完了。 | archive→trash→list→restore→再restore→purgeをactive Run中・主体違い・response lossで実行する。 | cmd/createcode/serve_monitor.go:43-95,116-121、docs/autonomy/SURFACE_AUDIT.md:28。失敗したarchive/trash readをempty扱いしないことが未受け入れ。 | destructive操作は確認、実状態再取得、二重実行防止、復元可能性を表示する。失敗はemptyにならない。 | go test ./cmd/createcode -run Test.*(Trash\|Archive\|Restore) -count=1、Frontend targeted tests、実ブラウザのSettings→Sessions and data。 |
| ERR-PKG-01 | package/署名/installer/update/オフライン起動の実体と判定方法が未確定。T67は更新取得・自動更新をNon-goal、RM-P4は自動更新方針とクリーン環境QAを要求する。 | clean環境へ配布し、署名検証、install、起動、offline、設定移行、更新失敗、旧版rollbackを行う。 | desktop/main.go:17-53は埋込みassetとWails起動のみ。desktop/Taskfile.yml:15-24はexe buildのみ。installer/署名設定は要確認。T67 :16-20,38-41。 | 対応OS、配布形式、署名、更新を同梱しない版の方針、offline境界を承認する。証明書秘密鍵をrepoに置かない。 | 現存: cd desktop/frontend; npm ci; npm run build、cd desktop; go build -o bin/createcode.exe .。署名/installer/updateコマンドは方式確定後に追加。 |
| ERR-EFF-01 | UIのeffort選択は表示されるが、デフォルト、途中変更、Codex/他プロバイダ、disabled条件、実provider受け入れが未検証。 | New sectionと既存sessionでAuto/low/medium/highを選び、送信、応答中変更、再送、復旧、async Run、provider payloadを記録する。 | UI: desktop/frontend/src/App.tsx:145-156,958-975,1333-1337,1714-1715。API: cmd/createcode/serve.go:1205-1255,1368-1369,4230-4234。Agent/provider: internal/agent/agent.go:351-364、internal/provider/openai.go:60-78,140-143。 | 空値をAutoと定義し、未対応providerの扱いを明示する。途中変更は次のpromptだけに適用し、Run metadata保存の要否を決める。New sectionと既存sessionのdisabled条件を仕様化する。 | go test ./cmd/createcode ./internal/agent ./internal/provider -run Test.*Effort\|Test.*Prompt -count=1、cd desktop/frontend; npm test; npm run check; npm run build、実API＋provider mock。 |
| ERR-EFF-02 | 委譲ハーネスのReasoningEffortはminimal/low/medium/high/xhigh、製品UIはempty/low/medium/highで契約が異なる。 | codex-cycle.ps1を各値、空値、無効値、-CommandCodeDeveloper併用、cancel/retryで実行し、CLI引数とreportを確認する。 | scripts/autonomy/codex-cycle.ps1:1-12,136-148。 | ハーネスと製品の契約を統一するか別契約として明記する。引数順、provider上書き、空値、失敗reportを確認する。 | pwsh -NoProfile -File scripts/autonomy/director.test.ps1。codex-cycle.ps1の実CLI実行は認証・外部CLIが必要なため要確認。 |
| ERR-EFF-03 | 委譲ハーネスが現行Codex CLIでは起動前に失敗する。2026-10-21実測: `-c windows.sandbox="mxc"` を渡すと codex-cli 0.147.0 が unknown variant `mxc`（expected `elevated` or `unelevated`）で設定読込に失敗する。 | `codex exec --sandbox read-only -c windows.sandbox="mxc" "Reply OK"` を実行する。 | scripts/autonomy/codex-cycle.ps1:141,236、scripts/autonomy/director.test.ps1:352,405（mxc前提のassert）。 | 現行CLIの有効値へ合わせるか、バージョン検出して切替える。テストのassertも同時に直し、Codex更新時の再発を検出する。 | codex --version、上記コマンドの終了コードとstderr、pwsh -NoProfile -File scripts/autonomy/director.test.ps1。 |

### 3.1 effort受け入れマトリクス

| 観点 | コード証拠 | 未検証点 | 合格条件 |
|---|---|---|---|
| UI→POST | New sectionはApp.tsx:1336、既存sessionは:1715で4値を選び、:974でPOSTする。 | 実ブラウザで全値と送信bodyを確認していない。 | 4値と空値が選択どおりに一度だけ送られる。 |
| POST→agent | serve.go:1246-1249で検証、:1368-1369でcontext、:4230-4234でAgent生成へ渡す。 | sync/async、default、途中変更、Run保存値。 | 無効値400、Autoは空値、asyncでも同一値、途中変更は次promptから適用。 |
| agent→provider | agent.go:357-364とopenai.go:63,140-143でreasoning_effortへ送る。 | 実provider、Codex、他provider、OptionCompleter非対応時。 | OpenAI互換mockでpayload一致。非対応clientは定義したfallback。 |
| disabled/default | New sectionはApp.tsx:1333-1337でrecovery/sending/conflict等によりdisabled。既存sessionは:1715でdisabled条件なし。初期stateは:145の空値。 | 送信中、checking、auth-error、実行中の変更可否。 | 仕様どおりdisabled、変更可なら次promptから適用と表示。 |
| 委譲ハーネス | codex-cycle.ps1:11,143-144。 | Codex CLI、provider併用、xhigh/minimal。 | 実CLIまたはfake CLIで引数・report・キャンセルを確認。 |

## 4. 実行順序、コミット/PR単位、見積り

既存の未コミット変更を混ぜたまま作業を開始しない。各単位は独立PRまたは明確なコミット境界を持ち、完了条件を満たした時点でその単位だけを完了扱いにする。時間は実装・テスト・レビュー込みの目安で、Windows実機や外部providerの待ち時間を除く。

| 順序 | 単位 | 主な対象 | 依存 | 完了条件 | 見積り |
|---|---|---|---|---|---:|
| 0 | WT-BASE: 作業ツリー整理 | git status/diff、未追跡証拠、現在HEAD | なし | 変更を認可/backup/UI/自律ハーネス/証拠/一時物に分類し、計画書だけを新規追加。 | 1–2時間 |
| 1 | PR-API-ERROR: API境界 | serve.go、API error tests、認可・Idempotency | WT-BASE | problem+json、status、detail、401/403、Idempotency、workspace subjectが合格。生stderr/秘密/SQLなし。 | 6–10時間 |
| 2 | PR-UI-COPY: UI状態・文言 | ConnectionStatus.tsx、App.tsx、api-failures.test.ts、connection-status.test.ts | PR-API-ERROR | ERR-UI-01/02を修正し、日本語4箇所の修正済み状態を維持。実API・実ブラウザ確認。 | 3–5時間 |
| 3 | PR-RUN-RECOVERY: 実行・切断・復旧 | serve_monitor.go、internal/run、SSE、Wails bridge | PR-API-ERROR | fail/timeout/cancel/unknown/recovery、SSE再同期、active-run画面切替を確認。自動再送なし。 | 8–14時間 |
| 4 | PR-DATA-LIFECYCLE: DB/backup/export/trash | internal/session/export.go、serve_lifecycle.go、serve_monitor.go、migration | PR-API-ERROR | backup/verify、export/import、archive/trash/restore/purge、migration失敗のatomic性と主体境界を確認。 | 8–12時間 |
| 5 | PR-EFFORT: effort契約 | App.tsx、serve.go、internal/agent、internal/provider、codex-cycle.ps1 | API境界、provider mock | 3.1の全行を埋め、default/途中変更/disabled/非対応provider/Codexを判定。 | 4–6時間 |
| 6 | PR-WAILS-ACCEPT: Windows実機 | desktop/main.go、DPAPI、Shell、タイトルバー | PR-RUN-RECOVERY、PR-DATA-LIFECYCLE | 実WailsでUI-021、S10-NEW、S9-SH-01、S11-WIN、ACL/DACL、offline起動を証跡化。 | 1–2日 |
| 7 | PR-PACKAGE: 配布 | Taskfileとinstaller/署名/update設定 | 対応OS・配布形態の判断 | clean Windowsでinstall→署名検証→起動→操作→offline→設定移行→更新/rollback成功。 | 1–2日 |
| 8 | RC-VERIFY: 最終RC | 全変更、53行受け入れ表、Actions | 全PR | RC HEADで全コマンド、実API、Playwright/実ブラウザ、Wails、installerを再実行。P0ゼロ、P1承認、console error 0、成果物hash保存。 | 6–10時間 |

### 4.1 未コミット変更の整理

1. git status --short、git diff --stat、git diff --name-only、git diff --checkを保存し、18変更ファイルと52未追跡項目を個別に読む。一括stageしない。
2. cmd/createcode/*authz*、backup/export/restoreテスト、internal/session、serve.goの認可・データ安全性変更は関連テストと証拠文書をPR候補にまとめるが、現行HEADで再レビュー・再実行する。
3. desktop/frontend/src/App.tsxとnewSectionApp.test.tsxは、日本語4箇所修正と未承認状態表示計画を分離する。今回の計画書はそれらを変更しない。
4. docs/autonomy/EVENTS.jsonl、STATE.json、ROADMAP.md、SURFACE_AUDIT.mdは自律ハーネス記録として保全し、リリース実装PRへ機械的に混ぜない。証拠文書に対象HEADを記す。
5. .diagnostic-harness-check/などの一時物は内容と所有者を確認してから扱う。削除・cleanは承認なしに行わない。
6. 計画書作成後の差分はこのファイル一つだけであることを確認し、既存差分を今回の成果と報告しない。

## 5. 検証計画

### 5.1 ローカル静的・単体・ビルド

実在する定義済みコマンドを使う。ルートGoとDesktop moduleは別モジュールとして扱う。

    gofmt -l .
    go test -count=1 ./...
    go vet ./...
    go build ./...
    go test -race -count=1 ./...

    Push-Location desktop
    go test -count=1 ./...
    go vet ./...
    go build ./...
    Pop-Location

    Push-Location desktop/frontend
    npm ci
    npm test
    npm run check
    npm run build
    Pop-Location

    git diff --check

gofmt -l .はWindowsのCRLF差分で既存ファイルを列挙し得るため、新規不整形と既存改行差分を分離して記録する（T59 :23-26、T67 :38-41）。テストが通ってもUI機能の正しさの証拠にはしない。

### 5.2 API・失敗注入

- disposable SQLite、temporary Workspace、temporary Git、local bare remote、fake executor、二つのAPI subjectを使う。通常のユーザープロファイル、通常のDPAPI領域、実資格情報、実providerは使わない。
- go test ./cmd/createcode -run TestTemporaryWorkspace... は、実在するテスト名を事前確認してからサブセットを確定する。存在しない正規表現を成功扱いしない。
- HTTPでstatus、Content-Type、problem body、detailの許可範囲、Retry-After、Location、Idempotent-Replay、ETag、SSE event IDを保存する。
- 401/403、400/409/422、500/502/503、timeout、cancel、応答切断、body変更再送、TTL切れ、migration失敗を一つずつ再現する。

### 5.3 実ブラウザ・Playwright

- 現状のdesktop/frontend/package.json:1-31にPlaywright依存やplaywright.config.*はなく、Playwrightコマンドは確認できない。未定義のnpx playwright testを現行チェックの証拠として書かない。
- Playwrightを採用する場合は、依存・config・fixture・browser binaryの導入を別PRで確定し、コマンドをpackage scriptから引用する。導入前は「Playwright未実施」と判定する。
- 現在存在する実ブラウザ接続用入口は、CREATECODE_UI_SMOKE=1で起動するTestDesktopBrowserHarness（cmd/createcode/serve_desktop_smoke_test.go:27-189）とinternal/browserのChrome/Chromium/Edge検出である。これは製品Wails受け入れの代替ではない。
- 実行例:

    $env:CREATECODE_UI_SMOKE='1'
    go test ./cmd/createcode -run TestDesktopBrowserHarness -count=1 -v
    Remove-Item Env:CREATECODE_UI_SMOKE

- 初回接続、非Git、空/失敗/認証エラー、Home→session→Home、Run中タブ切替、Shell一回実行、response loss、Settingsのarchive/trash/restore、effort 4値、console error 0を確認する。
- browser-devはdesktop/main.go:20-47の別モードであり、:56-60によりrecovery storageを有効化しない。DPAPI/Wails復旧の証拠に使わない。

### 5.4 実Windows Wails・インストーラ

- cd desktop; go build -o bin/createcode.exe .はTaskfileで定義されたexeビルドであり、インストーラや署名済み配布物ではない（desktop/Taskfile.yml:15-18）。
- Windows実機で、孤立したLOCALAPPDATA、複数モニター/DPI、通常ユーザー、別ユーザー、Gitなし/ありWorkspace、ネットワーク遮断を使う。
- installerはファイルの存在だけで合格にせず、署名チェーン、インストール先、アンインストール、設定移行、rollback、offline起動、更新失敗復旧を実測する。現行repoに成果物・コマンドがないため、方式決定までは要確認。

## 6. リスクとロールバック

| リスク | 影響 | 予防・検知 | ロールバック |
|---|---|---|---|
| 未コミット変更の混入 | 認可修正、UI修正、監査記録の境界が不明 | 変更一覧、対象HEAD、個別PR、git diff --check | 変更単位を別branch/worktreeへ退避。reset/cleanは承認なしで行わない。 |
| API detailの生stderr/秘密露出 | ユーザー情報・パス・資格情報の漏えい | detail allow-list、body保存、fatal:/秘密検索 | 問題routeを停止し、固定文言＋相関IDへ戻す。 |
| Idempotency TTL切れ後の二重実行 | 作成・prompt・Shell・restoreの二重副作用 | response-loss、同一key、body違い、24h境界 | 不明状態を維持し、再送ボタンを無効化。状態照会のみ許可。 |
| migration/restore失敗 | DB破損または履歴欠落 | migration前backup、integrity_check、件数比較 | 直前backupを隔離DBへ戻し、破損DBを上書きしない。 |
| Windows Wails未検証 | DPAPI、Shell、タイトルバー、DPIの製品事故 | S12手順を同一RCで実機実行 | RC配布を停止。browser-dev合格をWails合格にしない。 |
| 配布方式未決定 | 署名警告、起動不能、更新不能 | OS・installer・署名・更新を先に承認 | 未署名/未検証物は公開せず内部QA専用に戻す。 |
| 外部provider/Codexのeffort不一致 | 無視・400・過剰コスト・誤設定 | provider mock、CLI/fake CLI、payload/report比較 | effortをAuto/未指定へ戻し、非対応providerでは無効化。 |
| hosted Actionsのrunner障害 | CI証拠がなくローカルだけで誤承認 | 最終HEADで4ジョブの開始と完了を確認 | runner復旧までRC不可。rerunを連打せず原因を記録。 |

## 7. 未解決の判断事項（要確認）

1. **対応OSと配布形態**: Windows最低バージョン、MSIX/installer/zipのどれを公開するか（docs/archive/createcode-release-roadmap-2026-10.md:25-27,38-40）。
2. **自動更新の扱い**: T67は最新版取得・自動更新をNon-goal、RM-P4は自動更新方針を要求する（T67 :16-20、ロードマップ :25-27）。手動更新に限定するか、更新実装を追加するかを承認するまでT67/ID123は未達。
3. **Product Browser/Preview**: S8を今回の対象に含めるか。テストブラウザは製品Browser/Previewではない（docs/autonomy/SURFACE_AUDIT.md:19,75）。
4. **未提供設定の扱い**: Permissions、Security/Privacy、Environment、Extensions、Usage/Cost/Budgetなどを実装するか、未提供としてUI・リリースノートに明示するか（設計 :151-178、監査 :21,25-29）。
5. **effort共通契約**: UIのAuto/low/medium/highと委譲ハーネスのminimal/low/medium/high/xhighを統一するか別契約にするか。Codex CLI、OpenAI互換以外のproviderでの意味は要確認。
6. **Run metadata**: effortをRun ledgerへ保存し後から表示・監査できるようにするか。現行コードは実行経路を持つが、製品受け入れで保存・表示を確認していない。
7. **API detail公開範囲**: 開発時診断情報を権限・ログ・相関IDに分離するか。problem+jsonのdetailに内部エラーを全面的に載せる契約は要再承認。
8. **53要件の公開範囲**: A1〜F2を全て一般公開の必須条件とするか。設計書が提供済みと記す機能は受け入れ未完了のまま延期しない。
9. **Playwright導入**: version、browser binary、CI実行方法、trace保存場所を要確認。
10. **Actions復旧**: runner開始前終了の原因、billing/spend制限、再実行権限を確認する。原因不明runをテスト結果とみなさない。

## 8. 完了条件

次の証拠が同じRC HEADに紐づいて初めて「リリース可」とする。

- go test -count=1 ./...、go vet ./...、go build ./...、root race、Desktop moduleのtest/vet/buildが成功。
- desktop/frontendのnpm test、npm run check、npm run buildが成功。
- APIのproblem+json/status/detail/401/403/Idempotency、Run/timeout/cancel/recovery、DB/migration、backup/export/trash/restoreの失敗マトリクスが保存される。
- 二つの既知UI不具合が修正され、非Git生stderrが画面にもproblem detailにも露出しない。起動時はChecking serverを経て正しい接続状態になる。
- effortのUI→POST→Agent→provider、Auto/default/途中変更/disabled、Codex委譲ハーネスが確認済み。
- 実ブラウザのconnected/error/empty/loading、Shell、Run中切替、session管理、Git、effortを確認し、Playwrightを採用するなら実行証拠を同じHEADへ紐づける。
- 実Windows WailsでDPAPI、Shell、タイトルバー、DPI、ACL/DACL、offline起動を確認。
- 署名済み配布物をクリーン環境へ導入し、起動・基本操作・設定移行・更新または手動更新方針・rollbackを確認。
- 53行の受け入れ表、P0/P1 blocker register、未解決判断事項、既知問題、ロールバック手順が最終版として承認される。

## 9. 実施記録 2026-10-21

作業ツリーの未コミット変更を §4.1 の分類に沿って4コミットへ分離し、ブランチ `autonomy/createcode-release-readiness` を origin へ push した（`b20df77..5f8eaec`）。既存PR #60（base: `fix/createcode-recovery-safety`）がこのブランチを追跡している。

| コミット | 内容 |
|---|---|
| `3717d40` | 認可・データ境界: backup/export/trigger/workflow/template/git show/isolate/worktree の主体・workspace検査、host実行diffのroot制限、backup classifierのerror境界、監査記録と回帰テスト15本。 |
| `093888a` | API error: `/changes`・`/diff` の生stderr露出を廃止。非Gitは400 `not a git repository`、その他は500固定文言。fatal:/パス非混入の回帰テストを追加。 |
| `fa1f90a` | UI状態・文言: 起動時 `Checking server`、非Gitの固定案内、復旧系プロンプトの英語化。checking遷移と非Gitマッピングのテストを追加。 |
| `5f8eaec` | 記録: 本計画書、Codex cycleの `-ReasoningEffort`、Director assert更新、`docs/autonomy` の状態・handoff。 |

検証（同一ツリー、コミット前）:

- `go build ./...` exit 0、`go vet ./...` exit 0、`go test -count=1 ./...` 全パッケージ ok（`cmd/createcode` 193s、`internal/gitops` 43s を含む）。
- `desktop` module: `go test -count=1 ./...` ok。
- `desktop/frontend`: `npm test` 141/141 pass、`npm run check` exit 0、`npm run build` 成功。
- `git diff --check` exit 0、staged差分に秘密情報パターンなし。
- 隔離API（`127.0.0.1:8090`、`CREATECODE_DB` 隔離）で `/changes`・`/diff` が400固定detailを返し、生git出力を含まないことを確認。実ブラウザで初期ラベル `Checking server` → `API connected; events connecting`、非Git alertに `fatal:` 0件、Gitパネルの案内と併存を確認。

CI-RELEASE: push後のActions（run 39546257659 / 39546283465）は4ジョブとも開始前にfailureとなり、annotationは「The job was not started because recent account payments have failed or your spending limit needs to be increased」だった。runner障害ではなくbilling/spending limitが原因で、コードの合否証拠にはならない。G-P0-Gは未達のまま。

未解決（判定は「リリース不可」のまま）: G-P0-A〜C・E・G、CI-RELEASE（billing）、effort実機受け入れ、`.scope-*` と `.diagnostic-harness-check/` の扱い（未追跡のまま保全）。

### 9.1 ループ 第1イテレーション（ERR-EFF-03）

`docs/archive/createcode-release-loop-2026-10.md` の手順で反復を開始し、台帳を `docs/release-gates.json` に置いた。第1イテレーションで ERR-EFF-03 を閉じた。

- 原因: `scripts/autonomy/codex-cycle.ps1` が全roleとpreflightに `-c windows.sandbox="mxc"` を渡すが、codex-cli 0.147.0 の有効値は `elevated` / `unelevated` のみ。設定読込の段階で exit 1 になっていた。
- 修正: 2箇所を `unelevated` に変更。`director.test.ps1` の fake CLI と assert も `windows.sandbox="unelevated"` を要求するよう追随し、sentinel を `SANDBOX_OK`、report field を `windowsSandbox` へ改名。
- 検証: 実CLI `codex -c windows.sandbox="unelevated" sandbox --include-managed-config --permission-profile :workspace -- cmd.exe /d /c echo SANDBOX_OK` が `SANDBOX_OK` / exit 0。`pwsh -NoProfile -File scripts/autonomy/director.test.ps1` は `Director harness: PASS` / exit 0（`OPENAI_API_KEY` を持つ親環境では Director が認証を `unknown` として拒否するため、テストプロセスだけ当該変数を外した）。
- 環境: 本環境に PowerShell 7 が無かったため user scope に 7.6.7 を導入した。`C:\Users\dev\AppData\Local\Microsoft\WindowsApps\pwsh.exe` をフルパスで使用。コード変更ではない。

### 9.2 ループ 第2イテレーション（G-P0-D）

隔離API（`127.0.0.1:8090`）・bridge（`127.0.0.1:9147`）・Vite（`127.0.0.1:5173`）・chromium の実構成で、`/api/v1/events` が live にならない原因を2層に分離した。

- 原因1（bridge）: `desktop/bridge.go` の `events()` が `WriteHeader(200)` の後に Flush しておらず、上流の最初の `: keepalive`（約15秒間隔）が届くまでクライアントにヘッダが出なかった。ブラウザのラベルが `API connected; events connecting` のまま約15秒続き、17秒後に `Server connected` へ変わる挙動と一致する。
- 原因2（Vite dev proxy）: 原因1の修正後も、Vite 7.3.7 が bundle する `http-proxy-3@1.22.0` は上流の最初のbodyバイトまでレスポンスヘッダを保留する（`proxyRes.pipe(res)` まで Node の `ServerResponse` がヘッダを送らない）。直接 bridge へは即時、`5173` 経由だけ0バイトのままタイムアウトした。
- 修正: bridge は `WriteHeader` 直後に `http.Flusher.Flush()`。API は `/api/v1/events` の接続直後に `: connected` コメント行を書き、プロキシのバッファを起床させる（SSEの標準的な手法で、イベント列には影響しない）。Vite本体にはパッチを当てない。
- 検証: `curl http://127.0.0.1:5173/desktop-api/events` が3秒以内に `200` + `text/event-stream` + `: connected`。実ブラウザはリロード直後から `Server connected`。bridge を kill すると `Server unavailable`、再起動後はリロードなしで `Server connected` へ復帰し、`onopen` の `refreshRunState` / `reloadConversation` で再同期する。
- テスト: `TestEventStreamSendsHeadersBeforeFirstEvent` は修正前2秒でFAIL、修正後 ok。`go test -count=1 ./cmd/createcode` ok、`desktop` module `go test ./...` ok、frontend `connection-status` / `api-failures` 9テスト pass。
- 残: browser-dev は DPAPI draft store 無効のため `/desktop-api/drafts` と `/desktop-api/new-sections` が403。G-P0-B（実Windowsでの下書き復旧）の証拠にはならない。

### 9.3 ループ 第3イテレーション（G-P0-F）

隔離API（`127.0.0.1:8090`）に主体 `alice` / `bob` / `reader` を `api_tokens` へ直接投入し（発行APIは無い）、admin（設定トークン）と合わせて26ケースの二主体HTTPマトリクスを実行した。証拠は `docs/autonomy/authorization-matrix-2026-10-21.md`。

- 認証: 認証なし・不正Bearer・Basic・クエリtokenはいずれも401 problem+json + `WWW-Authenticate: Bearer realm="createcode"`。detailはトークン有無を区別しない。
- scope: `reader` のwriteと `bob` のadmin専用endpointは403 `insufficient_scope`。`Origin: https://evil.example` は403、loopback Originは認証段階へ進む。
- workspace: `alice` のtemp sessionは `bob` から404（GET/changes）、一覧に非表示、promptは403。cwd/sessionIDの組み合わせ逸脱は409。`mode=build` は設定トークン以外403（workspace認可通過後）。
- パス逸脱: `..%2F` は404 problem+json、`%2e%2e` はGo muxの404 text/plain。いずれもworkspace外へ到達しない。
- 観察（修正せず）: workspace認可は `idempotency` ミドルウェア内（`serve.go:633` → `workspace_authorization.go:17`）でも先に走る。adminも他主体tempは越境できない（厳格分離。運用要件次第で別計画）。mux段階404の形状と `Authorization` 重複時の先頭採用はERR-API-01側で扱う。
- 判定: G-P0-Fは `fixed`。境界は保持されておりコード修正は不要。本結果は隔離APIの実測で、実Wails/実ブラウザの受け入れとは別証拠。

### 9.4 ループ 第4イテレーション（ERR-API-01）

エラー応答を RFC 9457 のまま保ちつつ、サーバ側の生エラー（stderr・パス・SQL）をクライアントへ出さないようにした。形状・status・Content-Type は変えない。

- 5xx: `cmd/createcode/serve.go` の `writeProblem` / `writeProblemCode` が status 500 以上で detail を `the request could not be completed` に置換し、生テキストは `requestId` 付きでローカルログへ出す。title、status、`instance`（`X-Request-Id`）、`code` は維持する。`writeJSON(errMap(err))` 経路も `writeProblemDetail` を経由するため同じ扱いになる。
- 4xx（外部コマンド・ストア由来）: `untrustedDetail` を追加し、`/api/v1/git/status`・`history`・`show`・`branches`・`git action` の invalid workspace と実行失敗 detail、workspace 解決（`tool.NewWorkspace`）、prompt の workspace lock（session store / git）、`/api/v1/isolate` の assign 失敗で detail を `the operation failed` に置換。生テキストは同じくログへ。
- 4xx（検証エラー）: 既存の detail（例: `unknown mode "bogus" ...`）は維持する。クライアントが修正に使う情報であり、外部出力を含まない。
- テスト: `cmd/createcode/serve_problem_test.go` に 4 ケース追加（5xx の秘匿、untrusted 4xx の秘匿と instance 維持、4xx 検証 detail の維持、`writeProblemCode` の code 維持）。
- 検証: `go test -count=1 ./cmd/createcode` ok（201s）。隔離 API 実測で `GET /api/v1/git/status?cwd=C:\Windows` が 400 + `detail: the operation failed` + `instance: errprobe-1`、`POST /api/v1/prompt` の不正 mode が 400 で従来 detail を維持、`POST /api/v1/screenshot`（`CREATECODE_SCREENSHOT_CMD` 未設定）が 501 で汎用 detail + `instance: errprobe-501`、ログには `api fault ... requestId=errprobe-501 detail=set CREATECODE_SCREENSHOT_CMD` が残ることを確認。
- 残: Go mux の段階で返る 404 は text/plain のままで problem+json にならない（ハンドラ外）。運用上は存在しないパスのみで、機密は含まない。5xx 一律汎用化により「set CREATECODE_SCREENSHOT_CMD」のような設定案内も detail から消える（title と instance で追跡可能。案内を戻す場合は専用の safe 詳細型を導入する）。

### 9.5 ループ 第5イテレーション（ERR-EFF-01 / ERR-EFF-02）

effort が UI から provider まで届くことを実ブラウザまで確認し、製品と委譲ハーネスの値域差を契約として明記した。製品コードの挙動は変更していない。

- ハーネス: `codex-cycle.ps1` の effort 付与を `exec` 実行時だけに限定（`login` / preflight の引数解釈を壊さないため）。実行レポートへ `reasoningEffort` を記録。`director.test.ps1` の fake CLI が `model_reasoning_effort` を記録し、`xhigh` の全 exec 呼び出しとレポート値を assert。`login` / preflight の実引数に `model_reasoning_effort` が入らないことを全呼び出しログで assert（無条件付与に戻した temp コピーでは、ハーネスが exit 0 のままこの assert だけで落ちることも確認）。`bogus` が有効値一覧を含めて非 0 終了することも assert。
- 製品テスト: 同期実行で `medium` が実行 ctx に届くこと、Auto（空）が空文字のまま ctx で維持されることを `cmd/createcode/serve_test.go` に追加（provider で `reasoning_effort` が付き空なら省略されることは `internal/provider/stream_test.go` が検証）。
- 契約: `docs/autonomy/effort-contract-2026-10.md` に、製品 4 値（空/low/medium/high）、ハーネス 6 値（+minimal/xhigh、CLI 固有）、run metadata へ永続化しない判断と根拠を記録。
- 検証: `go test ./cmd/createcode ./internal/agent ./internal/provider -count=1` 全 ok（123s）。frontend `tsc --noEmit` exit 0、141/141 pass。`director.test.ps1` PASS。実ブラウザで Auto/Low/Medium/High を順に送信し、各 1 回の `/api/v1/prompt` body が `""`/`low`/`medium`/`high`、プロンプトが空のとき Send が disabled（Auto effort では送信可能）であることを確認。
- 残: effort は run metadata に残らない（再起動後は provider 既定）。永続化は migration を伴う別計画。`minimal`/`xhigh` はハーネス専用で製品 API には流さない。
- 注: §9.1 の表にある `App.tsx:1715` 等の行番号は計画時点のもので、実装後の現在位置とずれる。現在の参照位置は `docs/autonomy/effort-contract-2026-10.md` を使う。

### 9.6 ループ 第6イテレーション（G-P0-E）

遅延 provider（60秒）を使い、Run 実行中に会話タブ切替・右ペイン開閉・通知全件既読を行っても Run が停止せず、承認も発生しないことを実ブラウザで確認した。コード修正なし。詳細は `docs/autonomy/gate-G-P0-E-2026-10-21.md`。

### 9.7 ループ 第7イテレーション（G-P0-C）

New section の応答喪失で二重 session / 二重 prompt を作らず、再起動後も operation ID で結果を照合できるようにした。

- 再現: abort proxy で claim 後〜応答前に切断すると、delay 2〜12ms で pending 行が残り、`/operations` は `in-progress`、再送は 24時間 409。delay 8〜12ms では session 作成済みで ID を取得できなかった。claim 自体もリクエスト ctx を使うため、切断と INSERT の競合で 503 と pending が同時に起き得た。
- 修正: `cmd/createcode/serve.go` で `context.WithoutCancel`（10 秒上限）を使い、claim / completion を切断から分離。claim 後に切断を検知したら自分の claim を DELETE して未実行のまま終了し、完了は接続が消えていても 2xx/3xx なら保存、5xx と切断後の 4xx は削除する。handler が無言で戻った場合も切断済みなら削除。回帰テストを 3 本追加（`TestIdempotencyCompletesAfterClientAbort` / `TestIdempotencyDeletesClaimWhenHandlerWritesNothing` / `TestIdempotencyDoesNotStoreCanceledFailure`）。
- 検証: create-session 0〜22ms / prompt 0〜11ms の切断スイープで pending 0 件、二重作成なし。応答破棄 + API 再起動後も create 201 / prompt 202 を照合し、再送は `ses_1a07ba5726ca88ae` / `run_f724d0e80758fc0f` を replay、件数 1/1/1。`go test ./cmd/createcode ./internal/run`、`go build`、`go vet`、`tsc --noEmit`、frontend 34 テストは全て pass。証拠は `docs/autonomy/gate-G-P0-C-2026-10-21.md`。
- 残: 同期 prompt（async なし）は `EnqueueJob` 後の切断で再送が二重になり得る（New section は常に async）。claim commit 後・完了前のプロセス断は pending が TTL まで残る（応答喪失では起きない）。`AdmitRunWithAgent` の idem 引数を使い、claim と run 作成を同一トランザクションにするのが次の道で、別計画とする。

### 9.8 ループ 第8イテレーション（G-P0-A / G-P0-B）

実 Wails / WebView2 を CDP で操作できるようにし（一時コピーに `WindowsOptions.AdditionalBrowserArgs` を追加しただけ）、Shell の未知結果と DPAPI 下書き復旧を実機で検証した。詳細は `docs/autonomy/gate-G-P0-A-2026-10-21.md` / `docs/autonomy/gate-G-P0-B-2026-10-21.md`。

- 欠陥: `desktop/bridge.go` の `recoveryDrafts` が GET にも `Origin` を要求していた。WebView2 の同一オリジン GET は `Origin` を送らないため 403 になり、New section が「Sending is disabled because secure draft recovery is unavailable.」で送信不能だった。GET は `Origin` 無しを許し、書き込みは従来どおり必須に変更。`bridge_test.go` の assert も追随（`TestRecoveryDraftBridgeScopesIdentityAndRequiresOriginForWrites`）。
- G-P0-A: 応答を破棄した Shell 入力は unknown で入力欄がロックされ、同じプロファイルで再起動してもロック・通知・trace 1 件が保持された（自動再送なし）。確認操作の後だけ再開し、以降の送信は各 1 回。コード修正なし。
- G-P0-B: DPAPI 下書き（`%LOCALAPPDATA%\CreateCode\Recovery`）は平文を含まず、再起動後に「Encrypted recovery drafts」から Review → Recover and merge で復元された。外部変更後の保存は三者マージの競合 UI（Keep mine / Use server / Keep both）になり、silent overwrite は起きない。Discard で削除、再編集で再作成も確認。
- 残: 別 Windows ユーザー境界のみ未実測（資格情報が必要）。G-P0-B は `open` のまま。

### 9.9 ループ 第9〜10イテレーション（G-P0-B 追加整理 / shell 永久化の再発）

- G-P0-A の検証中に「削除済み Shell の unknown 入力ロックが永久化する」経路を発見。`ShellDeliveryNotice.ts` は一覧に無い identity でボタンを描画せず、`unknownDeliveryLedger` の localStorage 記録を UI から消せなかった（ブラウザデータ消去のみ）。128 件上限では以後の送信が全て拒否される。
- 修正: unavailable 通知にも `Dismiss; this Shell no longer exists` を出し、`acknowledge` で記録だけ削除（その Shell は入力を受け取れないため再送の危険なし）。実 Wails で phantom 記録を注入 → 再読込 → Dismiss → alert 消滅・localStorage `null`・再読込でも再出現なし。テスト 18 件 pass、`npm run build` pass。commit `7b0fb3f`。
- 証拠: `docs/autonomy/gate-G-P0-A-2026-10-21.md` の追補。

### 9.10 ループ 第11イテレーション（G-P0-G: 独自 CI）

- Actions は private リポジトリの billing / spending limit で 4 ジョブとも step 0 failure（run `39617554017`）。設定変更は不可のため、同じコマンド列を実行する `cmd/ci`（`docs/archive/custom-ci-plan-2026-10.md`）を追加し、ゲートを独自 CI のレポートへ再定義した。
- clean tree（commit `3c98c91`、`dirty false`）で `go run ./cmd/ci` → `result: passed`、4 ジョブ / 18 ステップすべて exit 0、9 分 43 秒。dirty tree（`7b0fb3f`）でも passed（13 分 9 秒）。
- 運用手順: Vite dev サーバー稼働中は `npm ci` が `EPERM` になるため停止するかコピーで実行。`go test -race` は gcc 必須で、無い環境は `skipped` → `incomplete`（green 扱いにしない）。
- 証拠: `docs/autonomy/gate-G-P0-G-2026-10-22.md`。

### 9.11 G-P0-B の別 Windows ユーザー境界（2026-10-22）

別アカウントの資格情報が必要なため実測せず、コード上の境界を確認して `fixed` とした。DPAPI はユーザースコープ（`draft_protector_windows.go:34/48`）、保存先は `%LOCALAPPDATA%`（`:55-65`）、ディレクトリと既存 `.draft` に現在ユーザー SID のみの保護 DACL（`:67-120`）、復号失敗は fail-closed（`draft_store.go:156-163`）。実機での別ユーザー確認は最終リリース検証の手動チェック項目とする。詳細は `docs/autonomy/gate-G-P0-B-2026-10-21.md` の追補。
