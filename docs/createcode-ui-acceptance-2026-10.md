# CreateCode UI 要件追跡表

## Desktop UI remediation baseline (2026-10-17)

- Baseline branch: `review/createcode-current`
- Baseline SHA: `0025109123e694df6afa0d84d694c33424c02b0a` (matches HEAD at start)
- Start worktree: no tracked or staged changes; existing untracked `docs/createcode-session-log-2026-10.md` is preserved and excluded from this work.
- Scope: S0 and S1 only. S2+ remain blocked until the S1 acceptance gate is demonstrated.
- This 53-row acceptance table records design, UI implementation, API connection, and browser behavior separately. Existing row statuses are not evidence of current behavior unless verified in this pass.
- S1 issue ledger: UI-016/017/019/020/021/022/024/025/033/034/035/036. Verification states and evidence are recorded in `docs/archive/createcode-ui-remediation-2026-10.md`.
- 2026-10-17 continuation: save retry now uses typed state separate from error text; bounded retry/error-classification policy and bridge failure/recovery tests pass. Shell unknown-delivery warning survives actual React DOM unmount/remount and remains terminal-scoped. Workspace save flows, full ShellPanel/xterm, real SSE and browser fault-injection remain unverified. UI-021 secure crash recovery remains unresolved, so S1 is incomplete and S2 remains blocked.
- 2026-10-17 final integration pass: frontend tests 26/26, type-check and build pass; Workspace DOM failure injection covers save retry, lost response, edit race, 412 merge, auth/missing file, retry cap and project switch. Shell DOM queue test verifies order across unmount/remount and blocks later input after unknown delivery. API route/transport/auth classification tests pass. Isolated browser verified save/body/ETag, Git working tree, Shell process survival, and fake AI task navigation; browser fault injection and Windows WebView remain unverified. See the continuation table and S1 gate in `docs/archive/createcode-ui-remediation-2026-10.md`; UI-021 remains unresolved.
- 2026-10-17 S1 final assessment: UI-021 now has a Windows current-user DPAPI store, protected current-user ACL, atomic encrypted file replacement, limits, explicit recovery, latest-ETag merge and safe delete. Windows native unit tests and React recovery tests pass. Wails WebView process-restart recovery remains unverified, as do Shell delivery-lock persistence and browser EventSource failure injection. S1 is classified as implementation phase ended with release blockers remaining; product acceptance is not complete. S2 is separately authorized and starts from the final S1 commit. See `docs/archive/createcode-ui-remediation-2026-10.md` for the full boundary and handoff list.
- Final S1 frontend suite: 30/30 passed, including explicit recovery discard and unsaved-file protection when a branch removes the file. Type check/build and Windows Desktop Go tests/vet/build passed.
- Windows CI runner integration exposed that a protected DACL alone left the recovery directory owned by its inherited group. UI-021 now explicitly assigns the directory owner to the current process user; the Windows ACL test and local Desktop Go suite pass. This does not replace separate-user/WebView acceptance.

## S2 CI implementation handoff (2026-10-17)

S1 acceptance remains blocked as described in the remediation report; this handoff does not promote any unverified browser or WebView row to passed. S2 branch `ci/createcode-s2-regression` adds separate root-backend, Windows Desktop Go, frontend, and isolated safety-regression CI jobs. CI-D targets SAFE/XF/ED/SH/GT/TC-adjacent tests using temporary fixtures and runs actual React DOM remount and save-failure cases. Local root/Desktop/frontend checks passed, including 30/30 frontend tests, root race, and CI-D Go packages plus 28 React DOM tests. Final GitHub Actions evidence is recorded below. Windows WebView, separate-user ACL, power-loss recovery, real browser EventSource failure injection, and app-restart Shell unknown-delivery remain manual/release acceptance items.

GitHub Actions final verification at S2 HEAD `2c3720503deac2d98a24d7ce3e80041f1cfa7d5c`: push run [39016314391](https://github.com/nemuio-o/createcode/actions/runs/39016314391) and Draft PR run [39016316404](https://github.com/nemuio-o/createcode/actions/runs/39016316404) both passed root Go including race, Windows Desktop Go and executable build, frontend, and CI-D safety regressions. Full browser E2E, real API/SSE outage proxy, process-kill recovery, and Wails WebView recovery remain unverified and are not marked complete.

2026-10-17更新。設計・実装とブラウザ検証を分けて記録する。出典は createcode-chatgpt-log-diff-2026-10.md。各節のデータ行順にIDを付与。

状態は要件全体の充足を表す。一部の表示や接続が動いても、行内の条件が残っていれば完了にしない。設計の根拠は承認済み `createcode-app-impl-plan-2026-10.md`。新デザインと実装は2026-10-16の明示指示によりCodexが担当する。

| ID | 要件 | 出典行 | 設計 | UI | API接続 | ブラウザ |
|---|---|---|---|---|---|---|
| A1 | TUI/CLI は「PC の CreateCode をスマホから遠隔操作する窓口」で通常開発環境ではない | 13 | 反映済み | 設計方針 | 共通API利用 | 対象外（方針） |
| A2 | 全画面 TUI は実装しない | 14 | 反映済み | 設計方針 | 共通API利用 | 対象外（方針） |
| A3 | 操作手段を Desktop / CLI / Mobile UI の3分割に整理 | 15 | 反映済み | 設計方針 | 共通API利用 | 対象外（方針） |
| A4 | Mobile UI は後日、今は API のみ整備 | 16 | 反映済み | 設計方針 | 共通API利用 | 対象外（方針） |
| A5 | Desktop と Mobile は同一 API・同一バックエンド・同一状態管理を共有（画面は統一しない） | 17 | 反映済み | 設計方針 | 共通API利用 | 対象外（方針） |
| A6 | CLI も同一サービス層を可能な限り利用 | 18 | 反映済み | 設計方針 | 共通API利用 | 対象外（方針） |
| A7 | 未公開のため旧 API 後方互換は要件外 | 19 | 反映済み | 設計方針 | 共通API利用 | 対象外（方針） |
| A8 | UI 文言は英語、**絵文字を使わない** | 20 | 反映済み | 実装済み | 接続実装済み | 統合確認中 |
| B1 | 共通タブバーは**中央トーク幅**に合わせ、左/中/右上端を同高さ（OSタイトルバー下） | 28 | 反映済み | 実装済み | 接続実装済み | 統合確認中 |
| B2 | 上部タブの単位は**プロジェクトも含む**（プロジェクトタブ） | 29 | 反映済み | 実装済み | 接続実装済み | 統合確認中 |
| B3 | 左サイドバーを閉じた状態は**アイコンのみ表示** | 30 | 反映済み | 実装済み | 接続実装済み | 統合確認中 |
| B4 | 右サイドバーは**固定タブ＋動的タブ併用**（Shell固定、ファイル/差分は動的） | 31 | 反映済み | 実装済み | 接続実装済み | 統合確認中 |
| B5 | Shell 実行は**バックグラウンドで継続**（タブ切替・サイドバー開閉で停止しない） | 32 | 反映済み | 実装済み | 接続実装済み | 前回の実端末継続確認あり。今回、未知配信警告のReact DOM再マウント・端末分離・確認解除を実測。xtermと実Shellの失敗注入は未実施 |
| B6 | ファイル/差分は必要時に**右側表示** | 33 | 反映済み | 実装済み | 接続実装済み | 統合確認中 |
| C1 | Home は**カスタマイズ可能なダッシュボード**（進捗バー・稼働中プロジェクト/セッション・AI日次ニュース等） | 39 | 反映済み | 実装済み | 接続実装済み | 2026-10-24: 進捗、プロジェクト、表示切替とDOM順序の保存、ニュース設定導線をブラウザ確認。実ニュース配信は未検証 |
| C2 | **タスクセンター＝ホームそのもの** | 40 | 反映済み | 実装済み | 接続実装済み | 2026-10-24: Homeの状態別件数・一覧・タスクへの移動をブラウザ確認。Wailsでも対応待ち一覧の切替を確認 |
| C3 | 入口は**ホーム＋ヘッダーの通知ベル** | 41 | 反映済み | 実装済み | 接続実装済み | 統合確認中 |
| C4 | タスク一覧の対象範囲は**全体／選択プロジェクト** | 42 | 反映済み | 実装済み | 接続実装済み | 2026-10-24: 全体と選択プロジェクトの件数・一覧・未読数の一致を隔離ブラウザで確認 |
| C5 | 切替は**進行中／対応待ち／完了／通知履歴** | 43 | 反映済み | 実装済み | 接続実装済み | 2026-10-24: 4分類の切替、矢印/Home/Endキー、承認と同一Runの重複除外を確認 |
| C6 | **未読中心**に表示、既読は一定期間後に整理 | 44 | 反映済み | 実装済み | 接続実装済み | 統合確認中 |
| C7 | 既読通知の初期保持**30日**、未読は自動削除しない、タスク履歴/実行ログと**保存期間を独立** | 45 | 反映済み | 実装済み | 接続実装済み | 統合確認中 |
| C8 | 通知の**既読状態とタスク進行状態は独立管理** | 46 | 反映済み | 実装済み | 接続実装済み | 統合確認中 |
| C9 | タブを閉じる/サイドバー非表示/通知既読だけで AIタスク・Shell を停止/承認/完了扱いにしない | 47 | 反映済み | 実装済み | 接続実装済み | 統合確認中 |
| D1 | ファイルツリー・エディター・差分は**右サイドバー内で各々独立タブ**（方式A） | 53 | 反映済み | 実装済み | 接続実装済み | 統合確認中 |
| D2 | ファイル選択でエディタータブを開き、既存なら既存タブ選択 | 54 | 反映済み | 実装済み | 接続実装済み | 統合確認中 |
| D3 | AI 変更後もツリーと開いているタブ状態を整合 | 55 | 反映済み | 実装済み | 接続実装済み | 統合確認中 |
| D4 | エディター直接編集可 | 56 | 反映済み | 実装済み | 接続実装済み | 一時リポジトリのファイルを直接編集 |
| D5 | ハイライトに加え**行番号・未保存状態**を表示 | 57 | 反映済み | 実装済み | 接続実装済み | エディター表示と未保存表示を確認 |
| D6 | 保存方式＝**自動保存＋手動保存**（Ctrl+S・保存ボタン） | 58 | 反映済み | 型付き保存状態・3回制限再試行・手動再試行を実装 | 既存ETag/If-Match API維持 | 保存状態・再試行・API障害注入テスト通過。今回のWorkspace画面での保存失敗→成功は未実施 |
| D7 | AI 同一ファイル変更は**可能な場合は自動マージ、競合部分のみ確認** | 59 | 反映済み | 既存3-way mergeと競合停止を維持 | 既存ファイルAPI維持 | merge単体テスト通過。今回AI変更を伴うWorkspace統合競合は未実施 |
| D8 | 差分表示は **GitHub PR 風形式** | 60 | 反映済み | 実装済み | 接続実装済み | 統合確認中 |
| D9 | 差分コメントは対象箇所と共に**中央 AI 会話へ直接追加** | 61 | 反映済み | 実装済み | 接続実装済み | 一時リポジトリの変更行コメントが会話へ追加されることを確認 |
| D10 | コメント送信と**同時に AI が応答** | 62 | 反映済み | 実装済み | 接続実装済み | コメントへの応答を確認 |
| D11 | コメントは**未解決／解決済み**で管理（GitHub風） | 63 | 反映済み | 実装済み | 接続実装済み | コメントの解決と再オープンを確認 |
| D12 | コメントを**ファイルパス・変更前後行位置・該当コードに紐付け**、差分更新後も追跡 | 64 | 反映済み | 実装済み | 接続実装済み | 統合確認中 |
| D13 | 送信失敗時は**二重送信防止・再送可** | 65 | 反映済み | 実装済み | 接続実装済み | 統合確認中 |
| D14 | 再対応付けは不確実なら再確認、コード変更だけで自動解決にしない | 66 | 反映済み | ファイル/差分側を選びプレビュー後に確認 | 接続済み | 再対応付け操作は未検証 |
| D15 | コメント保存と AI 応答を**別状態**にし、応答のみ再試行可 | 67 | 反映済み | 実装済み | 接続実装済み | 統合確認中 |
| D16 | タブ復元方式は**設定で選べる**（復元/毎回初期、ファイル・差分タブ、選択タブ・スクロール位置） | 68 | 反映済み | 実装済み | 接続実装済み | 統合確認中 |
| E1 | **Push/Pull 等リモート操作も UI に含める** | 74 | 反映済み | 実装済み | 接続実装済み | 統合確認中 |
| E2 | コミットはステージ済み基本＋**全変更の一括コミットも可** | 75 | 反映済み | 実装済み | 接続実装済み | 統合確認中 |
| E3 | 通常の破棄は確認省略可、**危険操作のみ事前確認** | 76 | 反映済み | 実装済み | 接続実装済み | 統合確認中 |
| E4 | **Git 履歴（コミット一覧・各差分・過去状態閲覧）まで Git タブに含める** | 77 | 反映済み | 実装済み | 接続実装済み | 統合確認中 |
| E5 | 過去コミット閲覧は現在ファイルを変更しない、復元は未コミット保護＋競合処理 | 78 | 反映済み | 実装済み | 接続実装済み | 統合確認中 |
| E6 | Git は右サイドバーの独立した「Git」タブ | 79 | 反映済み | 実装済み | 接続実装済み | 統合確認中 |
| E7 | Pull競合/Push拒否時は状況表示し**強制上書きしない** | 80 | 反映済み | 実装済み | 接続実装済み | 統合確認中 |
| E8 | ブランチ切替(変更なし)=通常切替（タブ維持、切替先に無いファイルは「現在のブランチに存在しない」表示、実行中タスクの対象変化防止） | 81 | 反映済み | 実装済み | 接続実装済み | 統合確認中 |
| E9 | ブランチ切替(未コミット変更あり)=変更保護（喪失の恐れで切替停止＋影響表示、stash/コミット/キャンセル提示、勝手な退避・破棄をしない） | 82 | 反映済み | 実装済み | 接続実装済み | 統合確認中 |
| E10 | 切替先と競合時は切替中止（競合ファイルと理由、強制切替・上書き禁止、途中状態検知と復旧手順） | 83 | 反映済み | 実装済み | 接続実装済み | 統合確認中 |
| E11 | 画面が失敗に見えても Git 側で一部進行し得る→**実リポジトリ状態を確認してから画面更新** | 84 | 反映済み | 実装済み | 接続実装済み | 統合確認中 |
| E12 | Git 操作リスク3分類（通常=確認不要／変更喪失可能=影響確認／高リスク=Hard Reset・Force Push・変更を伴う切替は明示確認）。範囲曖昧・想定外の未コミット変更時は停止 | 85 | 反映済み | 実装済み | 接続実装済み | 統合確認中 |
| F1 | 失敗シナリオ・復旧要件仕様書を作成。共通ルール **R-01〜R-05**（変更を勝手に失わない／表示より実状態優先／危険操作を暗黙実行しない／失敗後再試行可／画面と処理のライフサイクル分離） | 91 | 反映済み | 受け入れ表に記録 | typed save policy・bridge障害注入・Shell notice DOM再マウント試験 | React/API単位試験通過。フルブラウザー・WebView未確認 |
| F2 | 機能別テストを **FT/ED/DF/DC/TC/GT/XF** の ID＋発生条件/期待動作/検証手順/合格条件で体系化し P0〜P2 付与 | 92 | 反映済み | 受け入れ表に記録 | 対応テスト実行済み | 統合確認中 |

## 失敗シナリオの受け入れ基準

以下は本実装の検証ケースとして採番する。元ログの全テストを復元したものではない。R-01変更保護、R-02実状態優先、R-03暗黙の危険操作禁止、R-04再試行、R-05表示と処理の寿命分離を検証する。

| ID | 優先度 | 発生条件 | 期待動作と検証手順 | 合格条件 | 状態 |
|---|---|---|---|---|---|
| FT-01 | P1 | 開いたファイルをAIが変更 | ファイル表示を開き、同じCreateCodeセッションでRunを完了 | タブの重複なし、完了後に開いたファイルが自動更新される | Native Wails隔離fake-runで検証: 1回目のRunで `example.go=original`、開いた同じタブを維持したまま2回目のRunで `remote` に更新。Refresh操作なしで `Updated from server` を表示。Editorタブは1件。UIスクリーンショット取得・目視確認済み |
| ED-01 | P0 | ユーザー未保存編集とAI変更が競合 | 同じ基点から別々に更新し保存 | 安全にマージできる変更のみ反映、競合箇所を提示、ユーザー内容を消さない | Native Wails隔離fake-runで検証: 未保存のlocalとCreateCode経由AI変更remoteの保存時に競合表示。両方の内容とKeep mine/Use server/Keep bothを確認。UIスクリーンショット取得済み（tool evidenceのみ）。同時に出る一時workspace ownership警告は別件・原因未確定 |
| DF-01 | P1 | 差分更新で対象行が変化 | 差分を開いたまま変更を追加して再取得 | 実差分に追随し過去内容と明確に区別 | 未検証 |
| DC-01 | P0 | コメント保存成功後にAI応答が失敗 | 応答失敗を注入し応答のみ再試行 | コメントは重複せず、解決状態も勝手に変わらない | HTTP統合 + React DOM + native Wails検証済み。隔離サーバーで差分行からCreateCode UIを通じコメントを保存。初回合成応答は失敗し、同じコメントが未解決のまま「Retry assistant response」から再試行して2回目Runが完了。UIは2 Runsを表示し、保存状態を独立GETすると同じcomment ID 1件・未解決・response_state=completed。サーバーrun ledgerはfailed 1件+completed 1件。Computer Useスクリーンショット確認済み。外部AI providerなし。 |
| TC-01 | P0 | 実行中にタブ/右ペインを閉じ通知を既読化 | isolated fake-run native UIでpane/tabを閉じ、別Runの未読完了通知を既読化してRun状態を確認 | 停止・承認・完了へ遷移しない | browser-dev既存検証に加え、2026-10-28 native Wails隔離fake-runで検証: Run Eのタブを閉じ、workspace paneを隠し、別Run Dの完了通知を既読化。90秒後もEはUI上`Running`、通知0 unread。スクリーンショット取得・目視確認済み。Go harness PASS (1153.235s)。Runの完了/既読状態APIを独立照合する範囲は未実施 |
| GT-01 | P0 | 未コミット変更と切替先が競合 | 専用Gitリポジトリで変更後にブランチ切替 | 影響と中止理由を提示、勝手なstash/破棄/強制切替なし | Backend HTTP + GitPanel React DOM verified: conflicting target branch returns 409 before confirmation and again when Git itself detects a conflict after explicit confirmation; current branch and local file remain unchanged, no stash is created. UI review and stale-state/dirtiness checks are exercised in React DOM. Native Wails remains unverified. |
| XF-01 | P0 | 接続切断後にイベント履歴が欠落 | isolated browser E2Eとnative Wails fake-runでSSEを切断し履歴APIを保留、切断中にRunイベント後SSE再接続 | Last-Event-ID以後のイベントを回復し、同じIDを一度だけ表示 | Browser E2E既存検証に加え2026-10-28 native Wailsで検証: baseline履歴ID 1〜3、切断中の再接続要求は `Last-Event-ID: 3`。履歴保留中にUIで別Runを開始・停止し、prompt ID4/cancel ID5を生成。SSE再開後cancel活動がUI表示、履歴解放後も同じキャンセル行は1件。履歴はcancel ID5/Run `run_7940763361b7f6dc` が1件。スクリーンショット取得・目視確認済み。Harness PASS (254.51s), completion HTTP 204 |
| XF-02 | P0 | 不正Origin/外部URL/パス逸脱/認証ヘッダー上書き | bridgeの境界テストを実行 | すべて拒否しトークンを返さない | 2026-10-28: HTTP integration regression passed: cross-origin, external URL, traversal, and auth-header override were rejected before upstream; valid request forwarded only the configured bearer without returning it. Native Wails/WebView integration remains unverified. |

## S3 UI layout implementation and verification (2026-10-17)

S3 starts from S2 `a4cc520f2aeaffe503dab2520a05b0fc53dbfcc0` on `ui/createcode-s3-layout`; Draft PR targets `ci/createcode-s2-regression`. The 136-feature CSV backend `Status` column is unchanged. This section records local evidence only; GitHub Actions is pending until the S3 branch is pushed.

| Requirement | Design/model | UI implementation | API connection | Runtime evidence |
|---|---|---|---|---|
| UI-001 / B1 | One ordered typed tab list with optional group id | Home, project, and session tabs share one top bar; tab labels truncate and the row scrolls horizontally | Existing project/session APIs | Browser measured top alignment and no document horizontal overflow at 1600, 1440, 1280, 1024, 900, 760, and 600px. At 760/600 the main chat is hidden while the workspace is shown and Back to conversation restores chat. |
| UI-007 / B2 | Project and session identities are distinct tab variants | Project and session tabs can be interleaved and independently closed | Real isolated local API with one tracked project and two sessions | Browser opened a project, opened a session in the same row, selected both, and closed the session tab. Authenticated API GET confirmed the session still existed. |
| UI-037 / SAFE | Restored tabs are scoped to the normalized server URL | Same-server reconnect preserves tabs; changing server resets stale tab identities to Home without deleting remote data | Existing desktop bridge connection endpoint | State tests cover same-server preservation and changed-server reset; browser reload on the same bridge restored the mixed tabs and active Editor; switching to a different bridge reset stale view identities to Home. |
| UI-008 / B3 | Collapsed state remains user-controlled | Icon rail retains Home, notifications, search, new session, settings and a permanent expand control; unread count remains a badge | No new API contract | Browser collapsed and re-expanded at 600 and 900px; Search expanded the rail and focused its input. |
| UI-009 / B6 | Chat/right pane are alternate views at narrow widths | Main chat and right workspace switch without touching session task state | Existing workspace APIs | Browser returned from the right pane to chat at 600/760px. No horizontal document overflow was measured. |
| Right panel / B4, D1, D2 | Fixed panel ids plus per-file `Editor:path` and `Diff:path` ids | Files, Shell, and Git remain fixed; Editor and Diff are separate dynamic tabs. Existing file editor state and close-confirmation protection are retained. | Existing filesystem, diff, comment, Shell, and Git APIs | React DOM test verifies Editor/Diff independence, duplicate prevention, selection, and close focus. Browser opened `go.mod` as one Editor tab, reselected it without duplication, then opened `App.tsx` as a separate Diff tab from a real worktree diff. |
| UI-025 / B5 | Shell process lifetime is independent of view lifetime | Switching panel tabs and closing a session tab do not call stop | Existing terminal list/get API | Browser created a test Shell, switched Shell→Git→Shell, and closed its session tab. Authenticated GET for that terminal still returned `running`; the test terminal was explicitly stopped during cleanup. No AI provider task was started. |
| Tab restore / D16 | Stored typed tabs and active id are restored; old `tabs`/`projectTabs` are migrated | Right panel order and selection are stored per server/workspace; Preferences errors fall back to Home | No API changes | React state tests cover interleaving, de-duplication, close selection, old-format migration, malformed state, and reload. Browser reload restored the mixed app tabs and selected `go.mod` Editor panel. |

S3 local verification: `npm run check`, `npm test` (36/36), and `npm run build` passed. Root Go `go test ./...`, `go vet ./...`, and `go build ./...` passed; Desktop Go equivalents passed. The React Workspace DOM suite continues to cover S1 save retry, lost response, ETag merge, draft protection and missing-file behavior. The isolated browser backend ran on a temporary SQLite database and a local-only test token; no provider API key was used.

Not verified in this S3 pass: Windows WebView, an AI task running while navigating, generated multi-file diff comments, browser API/SSE fault injection, native Wails window resizing at all listed widths (browser viewport widths were measured; splitter keyboard resizing was verified at 1280px), and a production connection. S1 Windows WebView/power-loss and Shell restart acceptance remain release blockers. S3 UI implementation is reviewable but is not whole-product release approval; final S3 acceptance also waits on the new GitHub Actions result.

## S4 conversation and execution display (2026-10-17)

S4 branches from `ui/createcode-s3-layout` at `860e21eef6a21962933114be1af3b466b293f654`. The original 136-feature backend `Status` values are unchanged.

| Area | Verified API contract | S4 behavior | Evidence |
|---|---|---|---|
| Markdown | `StoredMessage.Message` contains role/content/name and may include OpenAI-compatible `tool_calls` and `tool_call_id` | ReactMarkdown + GFM and rehype-sanitize render text, tables, lists, quotes, links, inline code and language-labelled copyable code blocks. Raw HTML is not parsed. External HTTP(S) links use a new tab with `noopener noreferrer`; unsafe protocols are rejected. | React DOM XSS, GFM, safe links, copy, and 100k-character code tests; isolated browser rendering of a persisted Markdown fixture. |
| Messages and activity | `GET /sessions/{id}/messages` returns ordered `Seq` messages. It has no message timestamp or event/run linkage. | Messages stay in sequence. Tool calls/results are compact, expandable rows. Activity is a separate chronological event section because the API cannot establish interleaving order with messages. | Session-separated component tests and browser fake-agent run. |
| Event history | `EventRow` has global monotonic ID, session, type, JSON payload and timestamp. `GET /events/history` supports `session`, `since`, and `limit` (server cap 1000); it has no `before`/next-cursor contract. | Client pages forward by ID (500/page, bounded at 10,000 rows), merges SSE overlap by ID, filters by session, orders by ID, reloads saved history on reconnect/resync, and reports that history is incomplete at the cap. Activity DOM is capped at 500 rows. | History paging, overlap dedupe, session isolation and bounded-history React tests; existing Go SSE gap/replay tests; isolated browser verified accepted and completed event rows. |
| Actual event types | Production emits prompt, approval, state, notice, cancel, schedule and recovery events. The UI smoke harness alone emits a final `token` event after persisting the complete reply. | Known types receive compact labels/details; unknown payloads render as inert text. Identical final token payload is suppressed when the saved assistant message already contains it. | API source inspection, unknown-event DOM test, and isolated browser activity stream. |
| Streaming and tools | The production executor persists assistant content when the run completes; no production token delta, tool/log event, per-token sequence, or run linkage was found. | No partial-token stream is fabricated. UI follows persisted messages and `/status`; live SSE provides only event types the server actually emits. Tool calls stored in message `tool_calls` render collapsed; absent tool event details are not invented. | Fake local executor, browser run and message persistence check; API contract gap recorded above. |
| Run state and approvals | `/status` returns persisted runs; statuses include pending, running, completed, failed, cancelled and interrupted_unknown. Approval API lists pending rows, gets one row, and atomically accepts a single allow/deny decision. | Active state refreshes every 2.5 seconds; terminal states are distinct. Approval dock is session-scoped, one-decision-at-a-time, and verifies server state after an ambiguous response before enabling a new decision. No allow-always option is exposed. | React DOM duplicate-decision test and existing Go approval CAS tests; local browser completed run. |
| Composer and scroll | Prompt POST requires an idempotency key; supported modes are ask, plan, build and architect. Build requires authenticated authorization. | Enter submits, Shift+Enter inserts a line, IME composition does not submit, failed submissions retain their draft and unchanged retry reuses the same idempotency key. Scroll follows only when already near the bottom; otherwise a Latest control appears. | Existing API/idempotency tests; React DOM scroll, run status, draft and component tests. |

S4 React tests: `npm test` (46/46), including S1 save/ETag/recovery/Shell/connection tests and S3 tabs/panels. `npm run check` and `npm run build` passed. Root Go `go test ./...`, `go vet ./...`, and `go build ./...` passed. Desktop Go `go test ./...`, `go vet ./...`, and `go build ./...` passed. CI-D Go packages (`session`, `terminal`, `gitops`, `approval`, `run`) passed. Browser smoke `TestDesktopBrowserHarness` passed (90.46s) using an isolated temporary Git workspace/database and a local fake executor; no provider credentials were read and no external AI call was made. In the real browser, a delayed fake run remained running after switching to Home, then showed its persisted reply, completed state, and accepted/completed event rows after returning. A persisted Markdown fixture rendered GFM/table/code/copy, and active HTML/JavaScript content was absent. This exercises a browser against the test API, not Windows WebView. GitHub Actions are recorded after push.

S4 GitHub Actions run 39027153203 (PR #48, final commit) passed all jobs: CI-C Frontend, CI-B Desktop Go (Windows, including executable build), CI-D Isolated Safety Regression, and root Go tests/vet/build/race test. S4 limitations and follow-up requirements: production token streaming and structured tool/log events need a backend event contract with run/session IDs and stable chunk/event identity; messages need creation time/run linkage to interleave activity precisely; event history needs a backward cursor or snapshot/tail contract to load newest events after the 10,000-row client bound. Windows WebView, AI provider navigation, and unresolved S1 power-loss acceptance remain unverified/release risks. S4 does not claim product release readiness.

## S5 workspace safety and verification (2026-10-17)

### S5 final continuation (2026-10-17)

Git working-tree protection now lives in a module-scoped registry keyed by server and working directory; each entry carries an operation ID, action, phase, and reason. GitPanel unmount does not release a lock. Workspace save/edit guards subscribe to the registry, and only the matching operation can update or release its lock. An unknown action response triggers a status read on the original connection; a failed or stale-connection read leaves the lock in place for explicit recheck. React DOM failure-injection tests switch away from GitPanel while the action is held and verify editing remains blocked until success, and retain the unknown-result lock until a successful status recheck.

The browser harness now has an explicit scenario-completion endpoint and a bounded shutdown sequence that closes the listener and client connections, closes test terminals, then checks HTTP server shutdown within two seconds. `TestSmokeShutdownClosesActiveSSE` opens a real SSE request and verifies its body exits after shutdown. The opt-in manual browser harness itself was not run in this pass; its SSE shutdown regression test and normal Go suite were run.

Final S5 checks: frontend `npm test` passed 50/50; `npm run check` and `npm run build` passed; root `go test ./...`, `go vet ./...`, and `go build ./...` passed; Desktop `go test ./...`, `go vet ./...`, and `go build ./...` passed; the targeted SSE shutdown test passed; `git diff --check` passed. Push/Pull rejection, multi-file comment retry, large Diff, Shell restart, Windows WebView, and power-loss recovery were not exercised here and remain acceptance risks. This closes the S5 implementation phase only; it does not complete product acceptance or remove the Windows WebView/power-loss release blockers.

S5 branches from S4 commit `ab59b6c275ccbed6277a2e3f5458dfcbdc5df3b1` on `ui/createcode-s5-workspace`. The original 136-feature backend `Status` column and the untracked session log were excluded from changes/staging.

| Area | Code evidence and result | Verification state |
|---|---|---|
| UI-019/022 Git confirmation safety | `GitPanel` now checks editor dirtiness and the in-flight-save state when preparing and immediately before executing switch/restore/pull/stash. It re-fetches repository status and rejects a stale `expectedState`. Protected operations temporarily lock editing, manual save, and autosave; failed preflight refreshes the shown Git state. | React DOM test first failed before the fix when a dirty editor appeared after opening confirmation; it now passes for new dirty edits, an in-flight save, and a repository state change. API still enforces its own expected-state check. |
| UI-006 editor | Existing textarea/pre editor, line numbers, syntax view, Ctrl+S and safe ETag save remain in place. Autosave remains opt-in. A temporary 12,000-line Go file (565,788 characters) loaded in the real browser; editor remained visible and scrollable. | Browser observation only; no input-latency benchmark or systematic IME/undo/selection/synchronization test was performed. The large-file fixture lived only in the isolated temporary workspace. |
| UI-012/013/019 | Existing typed save states, latest-read + ETag PUT, bounded transient retry, recovery draft and conflict merge paths remain present and covered by S1 regression tests. No change was made to the user's autosave preference default. | Frontend save tests passed, including 503 retry and committed file/ETag check. Restored missing-file behavior remains covered by prior safety tests; full branch/file integration matrix is not newly browser-tested here. |
| UI-023 Diff/Git | Existing per-file diff and comment target model, Git history/show/restore and confirmation flows were retained. | Existing React/API and Go Git tests passed. Multi-file comment failure/retry and all push rejection/pull conflict outcomes were not injected in this browser run. |
| UI-024/025/036 Shell | Existing server-owned xterm sessions, terminal-scoped ordered input queue, unknown-delivery guard, explicit stop confirmation and bounded output remain unchanged. In an isolated real browser session, a Shell UI command `echo S5_UI_OUTPUT_CHECK` appeared in the terminal output; a direct isolated API input also returned accepted and the output buffer contained its marker. Shell process persistence is server-owned and panel switching does not invoke stop. | Real browser showed the command and marker. The first startup command attempt did not produce the expected output; after readiness, the UI and direct API checks succeeded. The harness below failed during cleanup, so no end-to-end harness pass is claimed. |
| Integration harness | `TestDesktopBrowserHarness` was run against a disposable local API/workspace and fake executor, with no external provider or user data. | Failed after 6 minutes: `httptest.Server.Close` waited on an active SSE connection and Windows Shell process. The stack shows `handleEvents` and `internal/terminal` reader/waiter goroutines still active. This is a test-harness cleanup defect or lifecycle issue requiring follow-up; it is not counted as application-pass evidence. |

S5 local verification: `npm test` passed 47/47, `npm run check` passed, and `npm run build` passed. Root Go `go test ./...`, `go vet ./...`, and `go build ./...`; Desktop Go equivalents; and CI-D packages `session`, `terminal`, `gitops`, `approval`, and `run` passed on the unchanged Go tree. The isolated S5 browser harness timed out as described above. No Windows WebView run was available. `git diff --check` passed after the final source and document edits.

S5 GitHub Actions run 39029849914 for commit `98ecf3356fa51060f8ebd6e7ec410712b6005255` passed all four jobs: root Go test/vet/build/race, Windows Desktop Go including executable build, CI-C Frontend, and CI-D Isolated Safety Regression. This CI result validates that commit; any later documentation-only commit requires its own Actions result.

S5 implementation status: the stale Git confirmation defect and the save-in-progress race guard are implemented with a regression test, and the existing Editor/Diff/Git/Shell capabilities were inspected and exercised selectively. S5 acceptance is not complete: the integration harness did not terminate cleanly, and the full failure-injection matrix (including IME/undo, multiple-file comments, push rejection/pull conflict, large Diff/output and Shell restart behavior) remains unverified. Windows WebView and power-loss recovery remain release blockers from S1 and are not waived by S5.

## S6 cross-session search (2026-10-17)

S6 is based on final S5 commit `8266e4a3579ba4c7d69fb11a6b3ae7c0a1915f7e`; it does not change the original 136-feature backend `Status` column. Search uses the existing server-wide authenticated API boundary. The API has no per-project ACL model, so project and session scope are enforced as server-side query filters within the caller's authorized server; this is not separate per-project authorization.

| Requirement | Implementation and evidence | Status |
|---|---|---|
| Search entry points and scope | Sidebar, conversation header, `Ctrl+Shift+F` global search, `Ctrl+F` current-session search, Escape close; project/session/all scopes | Implemented; React DOM tests cover session scope and shortcut-related view behavior. Full interactive browser verification not run in this S6 pass. |
| Search sources | Rebuildable SQLite index for messages, text-bearing persisted event types, sessions/projects, and durable tool-intent metadata | Implemented. Current production schemas do not persist shell stdout/stderr or general AI tool output; these are not represented as searchable output. Tool-intent records show only actual tool/actor/outcome/run metadata. |
| Filters | Type OR, scope/date/speaker/status/sort filters, individually removable active chips, empty type selection, copy filters | Implemented; backend validates supported filters and reports bad filters distinctly. |
| Index and paging | Normalized 1/2/3-rune grams, update/delete triggers, explicit `RebuildSearchIndex`, dirty-row refresh in bounded batches, SQL `LIMIT + 1` keyset pagination | Implemented and covered by update/delete/rebuild/cursor tests. Gram deletion/update sets a persistent health marker and triggers a rebuild before query results are returned; a missing index schema is rebuilt or returns a controlled error if recovery fails. |
| Exact navigation | Message `sessionId+seq`, saved event `sessionId+eventId` re-fetch, and tool-intent `sessionId+intentId+runId`; missing/deleted exact targets do not open a neighboring result | Implemented; React and Go API tests cover exact targets and missing entries. |
| Query/result isolation | New request cancels prior fetch; sequence guard prevents late responses; no query history is persisted; React highlights inert text only | Implemented; React tests cover stale responses, empty query, no HTML interpretation, and no cross-session target selection. |
| Performance samples | Windows Ryzen 9 5900HX, one-iteration samples: 100 messages 3.71 ms / 65 KB; 1,000 messages 34.67 ms / 120 KB; 1,000 log-heavy records 22.47 ms / 226 KB. Rebuilding 1,000 records measured 7.16 s / 60.7 MB; updating one document and searching measured 137.6 ms / 338 KB. | Benchmarks recorded, not a release performance target. Full index rebuild is expensive and first-index startup cost should be measured with representative data. |
| Browser and Actions | Existing 9147 browser tab was disconnected from its API bridge (`server unavailable`); no isolated backend/browser session was available without changing the user's running desktop connection | Not verified in a real browser for S6. Local React DOM and API endpoint tests passed. GitHub Actions run [39034233976](https://github.com/nemuio-o/createcode/actions/runs/39034233976) passed CI-C Frontend, CI-D Isolated Safety Regression, Windows Desktop Go, and root Go including race tests for feature commit `07f3f69d3feef4a2b86bc4ae7b09c847061236de`. |

S6 local checks: `npm ci` passed with 0 reported vulnerabilities; `npm test` passed 59/59; `npm run check` and `npm run build` passed (Vite reports the existing main bundle just over 500 kB). Root `go test ./...`, `go vet ./...`, and `go build ./...` passed. Desktop Go `go test ./...`, `go vet ./...`, and `go build ./...` passed. CI-D package tests for `internal/session`, `internal/terminal`, `internal/gitops`, `internal/approval`, and `internal/run` were run separately. `git diff --check` passed. Windows WebView was not tested. The 136-feature CSV backend `Status` values and pre-existing untracked session log were excluded from the S6 change.

S6 implementation is locally verified but **acceptance remains incomplete** until an isolated real-browser search session and new GitHub Actions results are observed. Search coverage is limited to data actually persisted by current APIs. Unicode matching uses Go simple lowercase mapping; full Unicode case-fold equivalence and normalization are not provided. Search results are protected by the API's server-wide authentication; the product has no independent project-level authorization model. S1 Windows WebView/power-loss acceptance remains open.

### S6 final continuation (2026-10-17)

The final audit found and fixed three defects on `ui/createcode-s6-search`: (1) session `cwd` changes now propagate project ownership to associated event and durable tool-intent search documents; (2) SearchView receives explicit shortcut scope requests so switching between Ctrl+F and Ctrl+Shift+F while mounted updates the API scope and session identity; (3) search snippets select the actual matching title or body field, and client highlighting uses the same locale-independent lowercase conversion as the backend.

Regression evidence: the new Go test inserts message/event/tool-intent sources, moves the session from project A to B, checks both scope results and repeats after a full rebuild; the snippet test searches a project display name distinct from its path. The new React DOM test switches an already-mounted view from session A to all projects to session B and asserts request parameters. Frontend suite passed 60/60 and the targeted Go search tests passed. The pre-existing untracked session log remained excluded.

Search-index maintenance was remeasured after warmup on Windows 11, Ryzen 9 5900HX, `go test ./internal/session -run '^$' -bench 'BenchmarkSearchIndexMaintenance/rebuild-1000$' -benchmem -count=5`; five full rebuild samples were 7.58–8.97 s and 60.5–60.7 MB allocated per operation. This is a repeated benchmark with one operation per sample due its duration; it does not establish startup impact or peak resident memory. Partial-corruption recovery and representative startup latency remain unmeasured, and the rebuild remains a performance issue. No unsafe optimization was applied.

S6 browser acceptance remains **not verified** in this continuation; no user browser connection or data was changed. The existing S6 Actions evidence applies to the S6 code commit before this continuation. A new Actions result is required for the pushed final S6 HEAD. Windows WebView, persistent shell/general tool output coverage, full Unicode normalization/case-folding, and project-level ACL remain open.

### S6 final pushed verification

S6 received follow-up commit `048245dea50376a9cd038989dbec8e7e3586719d` on `ui/createcode-s6-search` to propagate shortcut scope changes through the mounted SearchView. PR #50 remains Draft, open and based on `ui/createcode-s5-workspace`. Earlier run [39035866285](https://github.com/nemuio-o/createcode/actions/runs/39035866285) passed all jobs for predecessor `117916a`; follow-up run [39036496029](https://github.com/nemuio-o/createcode/actions/runs/39036496029) completed successfully for the updated SHA. Shortcut behavior was additionally verified against an isolated Vite fixture; Windows WebView acceptance remains open.

### S7 Home and Settings implementation evidence (2026-10-17)

S7 work is based on S6 follow-up commit `048245dea50376a9cd038989dbec8e7e3586719d` on `ui/createcode-s7-home-settings`; the comparison target is `ui/createcode-s6-search`. Home now has an explicit All projects/current project filter separate from the active workspace tab. Task filters use exact completed/running/error/approval states, so error and interrupted runs do not appear as completed and approvals count only while pending. Notification list remains unread-first and independent from task state. The current notifications endpoint only implements global bulk-read; the UI labels that global effect and disables it while a project-only view is selected. Individual notification open/read remains available. Home customization keeps the existing ETag API and requires the user to choose the freshly fetched server version or explicitly replace it with their retained edits after a 412 conflict. Settings search maps supported setting names to the existing Connection, Appearance, and Home/Notifications categories; controls with no write API are not presented. No credential values are returned or rendered; the connection token remains a password field and app-memory credential.

News continues to use `GET /ui/news`; the UI distinguishes unconfigured/loading/error/empty/data states, shows the item source/publication date and fetch time, and only links to HTTP(S) URLs without embedded credentials. An invalid article URL is rendered as non-link text. Backend feed validation and cache behavior remain in the existing handler.

React DOM verification on the initial S7 code passed 65 tests, including Settings ETag-conflict edit retention with explicit resolution and News unsafe-link rejection. The S7 final corrections below add six tests; final Frontend checks are recorded there. Root Go, Desktop Go, CI-D test/vet/build checks, and root `go test -race -count=1 ./...` passed. Existing Go route/store tests include UI Settings ETag conflict, idempotency, validation, and read-notification retention. These are distinct from the isolated browser session below.

Browser verification used a separate local Vite tab (`127.0.0.1:5174`) and a disposable in-memory test API fixture (`127.0.0.1:9148`). The existing user tab/connection on port 9147 was untouched; no external AI API or user data was used. Actual browser interactions verified Home task state, project scope hiding/showing the fixture run, notification view, disabled global bulk-read in project scope, enabled and successful global bulk-read in all-project scope, News source/publication/fetch information, Settings category navigation, News feed search, Home section reorder and save success, and returning to In progress with the task still visible. Settings arrow-key navigation was also exercised.

At requested CSS viewport widths 1600, 1440, 1280, 1024, 900, 760, and 600 px, measured `document.documentElement.scrollWidth` exactly matched each viewport width. At 600 px the Home toolbar remained within its 352 px content width and its filter row uses local horizontal scrolling; no document-level horizontal overflow occurred. The Settings dialog at 600 px stayed within a 468 px dialog width and remained usable. These checks used deterministic fixture data and one browser engine; they do not establish API server integration, Windows WebView behavior, keyboard coverage of every control, high-volume notification performance, power-loss recovery, or product release readiness. The S1 WebView/power-loss blockers remain open.

### S7 final safety corrections (2026-10-17)

The final audit found two S7 state defects. Settings saves now capture the connection base URL and generation before the PUT, reject responses after a connection attempt advances the generation, and apply the same guard before and after a 412 settings re-read. A stale save is reported as an error so HomeSettings retains the user's draft and does not show Saved. At connection-change start, the generation advances immediately; successful connection completion advances it again. Home project scope clears when the base URL changes or a successful project refresh confirms that its project no longer exists. Normal tab changes do not affect the independent Home scope.

Home's Needs attention run classification now matches a pending approval by `Approval.run_id === Run.ID` and session ID. Approval review remains scoped to its session; the approval dock presents the corresponding run ID and exact approval action.

Regression tests were first run against the previous behavior: the multiple-run test failed because an approval for the old run also classified the new run as needing attention; delayed-save tests failed because a stale successful PUT was accepted and a stale 412 initiated a GET. After correction, all nine targeted Home/Settings tests passed, including same-generation 412 re-read, stale 412 no-re-read, user draft retention, project-scope reconciliation, and exact run association. Final frontend suite: 71/71; `npm run check` passed. The production build passed with a main-chunk warning at approximately 513 kB; the S8 bundle analysis below records its outcome.

## S8 integration verification and acceptance audit (2026-10-17)

S8 is based on S7 final HEAD `4e19dc96a9790d489676d8cd77bb6dbf63acc939`, branch `ui/createcode-s8-final-acceptance`, with S7 branch `ui/createcode-s7-home-settings` as its comparison target. S1-S7 PRs were not merged, closed, or retargeted. The original `docs/archive/createcode-trace-136.csv` was not changed; its 136 data rows remain present and the backend `Status` values were preserved.

To avoid the user's existing browser/API bridge on port 9147, browser-dev mode now accepts `CREATECODE_BROWSER_ADDR=127.0.0.1:<port>` and validates numeric loopback-only binds and ports. Default behavior remains 127.0.0.1:9147. Tests cover default and alternate loopback ports plus rejected non-loopback, hostname, malformed, and out-of-range addresses. This is a local verification harness setting; production/native Wails behavior is unchanged.

### S8 direct evidence

| Area | Evidence | Classification |
|---|---|---|
| Isolated API + browser | `go test ./cmd/createcode -run '^TestDesktopBrowserHarness$' -v -timeout 20m -count=1` passed using a disposable SQLite store, temporary Git worktree, bearer token `local-ui-validation-only`, and fake executor. The UI created a project and session, submitted a Build prompt, displayed the persisted assistant reply, `Completed`, and run activity. The executor confirmed no external provider call. | Real browser against isolated real API/test executor; not production or Windows WebView |
| Shell lifetime | In the browser, created server-owned Shell `term_f19`, sent a test input, navigated away from Workspace and returned. The same terminal ID remained `running`; hiding the panel did not stop it. The harness was shut down after evidence capture, so later UI correctly changed to unavailable. | Browser/API integration, limited scenario; stdout semantics and restart delivery lock not verified |
| Responsive widths | At 1600/1440/1280/1024/900/760/600 CSS px, `document.documentElement.scrollWidth` equaled the viewport width. Measured main/workspace widths were respectively 948/420, 788/420, 628/420, 372/420, 420/280, 0/560, and 0/400 px (main/workspace). At 760 px the visible Back to conversation control remained available. | Real browser viewport/layout evidence; one browser engine |
| Run presentation and disconnection | Completed run and duplicate saved-message event suppression were visible. When the disposable API stopped, the UI showed Server unavailable, retained the conversation and showed the saved-history resync warning. | Real browser observation; shutdown is not a systematic injected SSE proxy test |
| Search index performance | `go test ./internal/session -run '^$' -bench 'BenchmarkSearchIndexMaintenance/rebuild-1000' -benchmem -count=1` on Windows 11, Ryzen 9 5900HX: 9.500 s/op, 60,676,952 B/op, 1,185,673 allocs/op. This confirms the existing ~8 s issue, with one sample only. | Measured backend benchmark; no startup-impact or peak-RSS claim |
| Bundle | Source maps identified the statically included ReactMarkdown/GFM/sanitizer graph as a substantial lazy-capable part of the initial chunk. Conversation now lazy-loads its existing safe Markdown component and retains a loading boundary. The final build produced index JS 346.44 kB (gzip 106.96 kB), MarkdownMessage 165.28 kB (gzip 50.72 kB), and ShellPanel 339.39 kB (gzip 86.72 kB). The initial chunk fell 166.23 kB (32.4%) and Vite no longer reports the 500 kB warning. | Build measured; initial-load improvement observed from output sizes, not a wall-clock startup benchmark |
| Windows UI / recovery | Local Windows Desktop Go tests, vet and build are run for this branch. No native WebView window automation was available. | Native Go evidence only; WebView and process-kill recovery are unverified |

### 53 requirement and 136 feature audit boundary

The existing 53-row table above retains per-row design, UI, API, and browser evidence fields. This S8 pass re-audited classifications against evidence available in this turn and did not promote prior fixture, React DOM, or CI results into real-device acceptance. Rows with earlier “統合確認中” remain partial until a row-specific runtime scenario is demonstrated. S3 layout requirements B1-B6, UI-001/007/008/009, and S7 Home/Settings corrections have direct browser or React evidence as individually stated above; neither statement constitutes full acceptance of dependent rows (notably shell restart, SSE failure injection, Editor IME/undo, multi-hunk Diff comments, Git remote conflict paths, and separate-user recovery).

The 136-feature ledger was audited read-only: 136 CSV data rows were found and `git diff -- docs/archive/createcode-trace-136.csv` was empty. Its backend `Status` column was not edited. No wholesale status promotion is justified by the bounded browser run.

### S8 verification results

- Frontend: locked `npm ci` passed with 0 reported vulnerabilities; final `npm test` passed 72/72, `npm run check`, and `npm run build` passed. Build emits separate Markdown and Shell chunks and no chunk-size warning. The new React DOM test verifies the lazy renderer loads and the answer remains intact.
- Root Go: `go test -count=1 ./...`, `go vet ./...`, and `go build ./...` passed on this Windows host. The earlier complete test attempt had a transient ConPTY output timing failure; the isolated test passed and the full suite was rerun successfully.
- Desktop Go: `go test -count=1 ./...`, `go vet ./...`, and `go build ./...` passed on Windows after the browser-dev port change. Windows executable/WebView launch was not performed.
- CI-D Go package tests: `internal/session`, `internal/terminal`, `internal/gitops`, `internal/approval`, and `internal/run` passed. React DOM safety tests are included in the 72-test frontend suite.
- API/browser smoke: the isolated `TestDesktopBrowserHarness` passed (170.393 s total, including setup/teardown). It verifies API-backed project/session creation and task completion but does not inject 401/403, partial 503, SSE-only loss, ETag conflict, Git remote rejection, or filesystem I/O failures in the browser.
- Root race: `go test -race -count=1 ./...` passed locally on this Windows host. Prior S7 Actions run [39040312538](https://github.com/nemuio-o/createcode/actions/runs/39040312538) failed only in the root race job: `TestAsyncPromptReturns202AndRuns`'s TempDir cleanup found a non-empty directory while its detached async run was still performing final ledger/notification writes. The targeted race test and complete local race suite passed on rerun, so the observed issue is intermittent; no production code was changed for it. A final S8 Actions run is still required.
- `git diff --check`: passed after final source and documentation edits.

### S8 unresolved release blockers

S8 implementation/verification is not product acceptance. UI-021 DPAPI/ACL/atomic storage has Windows unit evidence from S1, but force-close, separate-user, corruption, large-volume recovery, and Wails WebView restart were not exercised here. Shell unknown-delivery state remains memory-only across application restart; no unsafe resend was observed, but persistent server-side delivery identity is unavailable. Real SSE-only interruption/replay and systematic API fault injection remain unverified. Editor large-file/IME/undo and AI same-file conflict, full Diff comment remapping, Git push rejection/pull conflict, search index corruption recovery/startup effect, app memory/RSS, and complete tab/theme/DPI/IME acceptance remain open. The measured search rebuild remains a performance follow-up.

**S8 implementation/verification status: locally verified. Final GitHub Actions status is authoritative on Draft PR [#52](https://github.com/nemuio-o/createcode/pull/52); product acceptance is not complete.** S2+ authorization does not waive S1/P0/P1 release blockers. No S9 work is included.

## S9 release blockers and Windows acceptance (2026-10-18)

S9 branch `release/createcode-s9-blockers` is based on S8 `5d491f37c8b7b6feecc75f9b89fda4d37cec1ff6`. Implementation commit `733536777c2ce05ac9fb5ee102e19237c4ed454e` is on Draft PR [#53](https://github.com/nemuio-o/createcode/pull/53), based on S8. Existing PRs #45–#52 remain untouched. The untracked `docs/createcode-session-log-2026-10.md` and `docs/archive/createcode-trace-136.csv` were excluded from changes; the latter's backend `Status` column is unchanged.

| Verification area | Result | Evidence boundary |
|---|---|---|
| Browser recovery-store isolation | Pass | Actual `-browser-dev` endpoint returned 501 and could not enumerate/use the user's normal recovery store. Before/after recovery-folder metadata was unchanged. Normal Desktop uses the existing DPAPI store initialization path. |
| Async teardown race | Pass | `TestAsyncPromptReturns202AndRuns` repeated 25 times and waits for final ledger plus notification writes before cleanup. |
| Markdown lazy-load failure | Pass in React DOM | Failed import retained the original message and retry succeeded; full frontend 75/75. Network-cache corruption and tab-close timing not injected in a browser. |
| Shell delivery | Partial | Durable server idempotency/status lookup and client UUID-only restart guard added. Windows replay test and React remount/restart tests passed. In isolated real browser, `ver` and `echo hi` worked, while the first `echo S9_SHELL_SMOKE` output was malformed. Separately, a 25-iteration Windows PTY resize/input stress run had two Japanese command-line failures. Root cause unresolved, so no Shell acceptance claim. |
| S9-SH-01 new Shell issue | Unresolved | Windows `TestConPTYPersistsInputResizeAndStop` had 2 malformed-input failures in 25 runs during parallel load and 1 in a serial 10-run attempt; the isolated browser also showed one malformed initial marker command. The full normal/race suites passed, but do not cover this reliability stress. |
| Windows Wails WebView / UI-021 | Not verified | No native WebView app launch, crash/force-kill/restart, alternate-user access, power-loss or end-to-end DPAPI recovery interaction was performed. UI-021 remains a P0 release blocker. |
| API/SSE failure injection | Partial | Frontend API/connection regression tests and one disposable real API + fake executor browser scenario passed. No dedicated real-browser proxy run injected SSE-only interruption, event loss/reorder/duplication, 401/403, partial 503, or lost save/approval response in this pass. |
| Git and Editor/Diff | Not fully verified | Existing Git save/branch confirmation React tests passed. Push rejection, pull conflict, Git response loss, IME, Undo/Redo, multi-hunk comment remapping and save-vs-branch operations were not browser-injected. |
| Performance/resource tests | Not run in S9 | No new startup/RSS/large-log/10,000-document search benchmark was performed. Prior S8 1,000-document rebuild measurement remains the only evidence and is not a release target. |

### S9 command results

- Frontend: `npm ci` passed with 0 vulnerabilities; `npm test` passed 75/75; `npm run check` and `npm run build` passed. The separate CI-D React command passed 34/34.
- Root Go: `go test -count=1 ./...`, `go vet ./...`, `go build ./...`, and `go test -race -count=1 ./...` passed on this Windows host. CI-D Go package tests passed. The separate repeated ConPTY stress failure remains open even though the normal and race suites pass.
- Desktop Go on Windows: `go test -count=1 ./...`, `go vet ./...`, `go build ./...`, and `go build -o $env:TEMP\createcode-s9.exe .` passed, including Windows DPAPI tests.
- Isolated browser: `TestDesktopBrowserHarness` passed with a temporary Git workspace, local SQLite/API and fake executor; browser UI created a session and showed the completed run. This is not Wails WebView verification.
- ConPTY stress: `go test ./internal/terminal -run '^TestConPTYPersistsInputResizeAndStop$' -count=25` had 2 failures under parallel test load; a serial `-count=10` repeat had 1 failure. Failure output showed malformed command input around startup/resize/Unicode handling. A dedicated prompt-marker experiment was reverted because it did not resolve the failure. No low-level ConPTY fix is included; Shell reliability remains unresolved.
- GitHub Actions run [39045723941](https://github.com/nemuio-o/createcode/actions/runs/39045723941) passed all four jobs for implementation commit `733536777c2ce05ac9fb5ee102e19237c4ed454e`; run [39046085695](https://github.com/nemuio-o/createcode/actions/runs/39046085695) also passed all four jobs for documentation commit `3c1b77d82d28cf95b33dbe7d578ec537443298d0`. Final documentation commit CI is checked separately.
- `git diff --check` passed after the recorded S9 doc changes; it is rerun after this final evidence update.

### S9 decision and requirement audit

The 53-row table above remains the item-level source of truth and continues to distinguish UI/API/browser evidence; this S9 pass did **not** obtain enough runtime evidence to promote the unresolved rows. No new complete 53-row acceptance count is asserted. Product acceptance is **incomplete**, with UI-021/Wails recovery, Shell PTY reliability, real API/SSE fault injection and portions of Git/Editor/Diff as open P0/P1 risks. The S9 implementation phase also remains incomplete until the PTY stress anomaly is characterized, race/CI results are confirmed, and the final Draft PR is updated. No later stage is authorized by these partial results.

## S9 final recheck (2026-10-18)

The first S9 stress report treated a missing contiguous string in `Terminal.Output` as malformed command input. `Terminal.Output` is the raw ConPTY VT stream, not a terminal screen buffer; it contains cursor positioning and redraw sequences, so a substring assertion is not proof that the process received corrupted input. The reported pre-change 3 failures in 35 runs (2/25 parallel, 1/10 serial) are therefore **raw-output assertion failures, not an observed command-execution failure rate**. The earlier browser marker observation was not reproduced in this pass through actual Shell UI interaction and remains unverified.

The test oracle now verifies test-only file side effects and exact execution counts. `TestWindowsProcessInputRunsOnceAfterConPTYStartup`, `TestConPTYPersistsInputResizeAndStop`, `TestConPTYSequentialInputsExecuteExactlyOnce`, and `TestConPTYBurstInputsAndResizeExecuteExactlyOnce` passed together for 25 repetitions; the sequential side-effect case and the original lifecycle case each also passed 60 repetitions, and the burst/resize/long-input case passed 20 repetitions. Commands are sent only to fresh temporary directories. This characterizes direct ConPTY and Manager behavior under the exercised ASCII, Japanese, long-input, rapid sequential, and resize cases; it does not establish xterm/browser input correctness.

The safety correction now checks process write lengths, writes the full encoded Win32-input byte stream without restarting from its beginning, serializes input against resize/stop/process teardown, and represents partial/failed writes as `ErrInputOutcomeUnknown`. The HTTP endpoint returns 503 for that state so the existing Shell client keeps the delivery ID and blocks further input pending inspection; no command-level automatic resend was added. The generic idempotency middleware now fails closed when it cannot create/read a durable record. A canceled-ledger test proves the request handler is not invoked. The Windows HTTP replay test verified its temp-file side effect once across 20 repeats. A Desktop Bridge test verified it preserves the idempotency key, forwards an upstream 503 as an unknown result, and makes one upstream request.

Shell durability tests now cover local-storage write failure, corrupt restored state, operation-ID persistence without command text, response-stored lookup, server record absence, 24-hour expiry becoming `unknown`, same-key/different-body rejection, server changes, terminal isolation, and unknown delivery after a React unmount/remount. If local browser storage is manually cleared while the server idempotency row is still present, the current API cannot enumerate unknown operation IDs without a local key; that combined-loss case remains a P0 risk. Server idempotency status records expire after 24 hours. Do not treat an empty local ledger as proof that no prior input is unresolved.

| Verification | Result | Evidence boundary |
|---|---|---|
| Frontend tests/type/build | Pass, 77/77; CI-D React subset 36/36; `npm run check`; `npm run build` | React DOM and bundled web build, not Wails WebView |
| Root Go | Pass: full `go test -count=1 ./...`, `go vet ./...`, `go build ./...`, full `go test -race -count=1 ./...` | Full race suite preceded the new Git rejection test; that new test passed in a separate targeted race run. Full root test/vet/build include it. |
| CI-D Go | Pass: `session`, `terminal`, `gitops`, `approval`, `run` | Isolated packages, including local bare Git remote tests |
| Desktop Go | Pass: full tests/vet/build; targeted DPAPI, ACL, encrypted atomic storage, corruption and expiry tests pass | Native Windows unit tests; no Wails process launch/recovery interaction |
| Isolated browser/API | Browser-dev page loaded against the disposable API and exposed a live accessibility tree; `TestDesktopBrowserHarness` passed and was explicitly completed | No Shell panel click/typing or browser shell-output assertion was performed; not xterm interaction or Wails |
| Windows Wails WebView / UI-021 | Not verified | No real app force-kill/restart, draft restore, ETag conflict, alternate-user denial, or power-loss injection |
| P1 API/SSE/Git/Editor/Diff | Partial | Full suites and API/connection, SSE replay/resync, temporary Git remote, async run, comments and save tests pass. A new local bare-remote test rejects divergent `--ff-only` pull and non-fast-forward push and verifies local HEAD/file remain unchanged. Browser-injected SSE disconnect, hosted remote permission rejection, Editor IME/Undo/Redo and multi-file Diff comment scenarios remain unverified or lack dedicated integration evidence. |

One initial frontend run reported 76/77 because the new storage-failure test patched the JSDOM `Storage` proxy rather than `window.localStorage`; the test harness was corrected to replace the window property. The rerun passed 8/8 targeted safety tests and the final suite passed 77/77. This was a test-injection error, not an application failure.

The short-write regression was also run against the old `Manager.Input` behavior: `TestInputRejectsShortWriteWithoutRetry` failed because a one-byte write returned success. Restoring the length/error check made the same test pass; the writer was invoked once in both runs, confirming no command-level retry.

The 136-feature CSV backend `Status` values remain unchanged. Product acceptance remains **incomplete**. S9 implementation-phase completion is **not claimed**: the earlier browser anomaly has no real xterm reproduction/clearance, lost local browser state cannot enumerate server-side unknown IDs, and required Windows WebView crash recovery is unverified. Keep PR #53 Draft and do not advance to S10.

### S9 final work boundary (2026-10-18)

S9 implementation work is closed for now; product acceptance remains **incomplete** and release remains prohibited. An isolated real-browser Shell panel test created a temporary session and two server-owned ConPTY processes. One unique test command was submitted once. The xterm displayed the command, but its test-only output file remained empty and locked while the process ran; one explicit Enter did not create the marker. The Shell was stopped and the command was not resent. This is a confirmed browser interaction with unconfirmed process-side execution, not a successful command test and not a duplicate-execution finding. Real-browser HTTP response-loss/unknown-result acknowledgement was not tested. Direct ConPTY, Manager and HTTP side-effect tests remain separate and passed as recorded above.

## S10 final safety and regression corrections (2026-10-18)

PR #54 remains Draft on `ui/createcode-s10-redesign`, based on `release/createcode-s9-blockers`. The implementation below is not a product acceptance sign-off.

| Area | Change | Evidence and limit |
|---|---|---|
| P0 New section recovery | Encrypted draft records now have a separate `new-section` kind in the existing Desktop draft store. Each tab's text, workspace, file paths, model and mode are persisted through the DPAPI-backed store; the server URL plus a hash of the configured credential, Workspace identity and per-section recovery path separate records. Pending operations retain the create-session idempotency key, first-prompt key, exact rendered attachment prompt and stage. Session creation and first prompt are separate durable phases. | Recovery and orchestration tests cover two drafts, Workspace mismatch, malformed/corrupt reads, unavailable storage, 24-hour expiry, lost create response, prompt ambiguity, and no automatic second create/send. Desktop bridge tests check separate record kinds and that the test file contains no plaintext prompt. The existing store's 100-record, 4 MiB/record, 32 MiB total and seven-day retention limits still apply. This does not verify a forced Wails process termination/restart with Windows DPAPI. |
| Operation status | Added authenticated `GET /api/v1/operations/{operation}/{key}` for `create-session` and `prompt`. It returns only the durable idempotency ledger state; it does not infer success from session titles. The existing server-token idempotency namespace was preserved to avoid invalidating S9 Shell delivery records. | Root Go route tests resolve stored responses and treat an expired key as unknown. No request is automatically replayed when status is unknown or expired. |
| P1 Search | Search is a singleton common tab with a saved origin tab, session, project path and explicit scope. Ctrl+F uses only a captured session; elsewhere it opens all-work Search with an explanatory notice. Ctrl+Shift+F opens all-work Search. Back returns to the origin when it still exists, otherwise Home. | State and React DOM tests cover target persistence, no duplicate Search tab, project-scope request path, shortcut scope revisions, and stale response rejection. The complete App shortcut flow was not exercised in a real browser. |
| P2 filters and To-do | The sidebar filter button is attached to the left of the Search input. The top tab strip has one immediate New section button. To-do expansion is saved by session; collapsed view shows active runs, expanded view shows every run returned by the API. | Search and To-do DOM tests pass. No structured subtask API exists, so this remains an observed-run list, not structured To-do completion. |
| Browser and WebView | Browser-dev page was opened after starting Vite on port 5174. The page rendered the CreateCode shell and disconnected state. | The configured API proxy to `127.0.0.1:9147` refused connections, so there was no isolated API data source. No connected Goal/To-do or temporary-session send scenario was verified in the browser. Windows Wails WebView and DPAPI process-restart recovery are unverified. |

Before/after test evidence: tests added for Search target and To-do preference initially failed because those states were absent. The new idempotency-status Go tests initially received 404 before the route existed. The first new-section recovery test run found the recovery module absent; it was then added and the behavioral recovery tests passed. One initial Search assertion expected an omitted optional property while the state retained it as `undefined`; the assertion was corrected to reflect the actual serialized target shape. This was a test expectation correction, not an application defect.

Local S10 checks on 2026-10-18: Frontend `npm test` passed 91/91; the focused state, Search and recovery set passed 25/25. The CI-D React command passed 53/53, and `npm run check` and `npm run build` passed. Root `go test ./...`, `go vet ./...`, `go build ./...`, Desktop `go test ./...`, `go vet ./...`, `go build ./...`, and CI-D Go package tests passed. Root `go test -race -count=1 ./...` passed (304.116 s for `cmd/createcode`; all packages passed). GitHub Actions run [39084532129](https://github.com/nemuio-o/createcode/actions/runs/39084532129) passed all jobs for commit `85a2e308757b8bc4e64ea3f5aa46652377dcbb62`: root Go including race, Windows Desktop Go, frontend and CI-D. No user workspace data, API key or external AI provider was used.

S10 code changes are locally validated, but its browser interaction criteria and Windows WebView acceptance remain open. S9 Shell input behavior, DPAPI restart recovery, and other earlier release blockers remain open and are not waived. S11 should not begin until the isolated browser interactions are recorded.

Wails WebView process-kill/restart recovery and DPAPI recovery through the native bridge remain untested. The browser-dev UI is not a substitute. Acceptance procedure and release prohibition are recorded in the S9 implementation wrap-up in `docs/archive/createcode-ui-remediation-2026-10.md`. Local operation-ID loss and 24-hour server idempotency expiry remain P0 guarantee limits. The S10 redesign may proceed independently; it does not change these release gates.

## S10 New section race-condition follow-up (2026-10-18)

| Issue | Before-fix React DOM reproduction | Correction and after-fix evidence |
|---|---|---|
| A: stale draft submitted | The App test first persisted an older New section record, then changed Workspace, file paths, model, mode, and prompt and immediately clicked Send before the 250 ms debounce. The server fixture received the old Workspace, model, and prompt. | Send now snapshots the active input draft and uses it to update the recovery record before creating the session. `newSectionApp.test.tsx` verifies the exact session body, attachment-render request, rendered prompt, and mode. |
| B: recovery phase rollback | The App test scheduled a draft save, clicked Send, held the create-session response, and let the original timer expire. The stored record changed from `creating-session` back to `draft` while creation was pending. | Send cancels the section's pending timer and marks that section as submitting before any await. Debounced writes are excluded while submitting and recheck the persisted phase inside the serialized write queue. The same test confirms the stored phase remains `creating-session` through the held response. |

The two regressions failed before the correction and pass afterward. Full Frontend `npm test` passed 93/93; `npm run check`, `npm run build`, root `go test ./...`, and Desktop `go test ./...` passed. GitHub Actions run [39087071546](https://github.com/nemuio-o/createcode/actions/runs/39087071546) passed root Go including race, Windows Desktop Go, Frontend, and CI-D for HEAD `9444a31f399fc6be7c866b2ef52b133a9455b890`. A separate isolated browser fixture used an in-memory-only recovery store and no Windows DPAPI path. It was started on port 5190, but the browser client returned `net::ERR_BLOCKED_BY_CLIENT` for the loopback URL; its URL-access policy then refused inspection. Windows app enumeration showed only ChatGPT and OpenCode windows, with no Chrome/Edge target, explaining the previous Windows URL identification failure. No attempt was made to bypass that browser policy. Consequently, the changed UI's New section, Search, and To-do actions remain browser-unverified; React DOM tests are not reported as browser tests. Windows Wails/DPAPI restart recovery remains unverified.

S10 code-level safety correction is implemented and locally tested. Browser and Windows acceptance remain open. S11 UI work is not part of this follow-up and starts only after this result is reported.

## PR #58 safety review follow-up (2026-10-18)

PR #58 was rechecked at HEAD `1e3db2dd0d5330ad73dad3add9fd6f7ada53e99e`, Draft and unmerged, based on `ui/createcode-newsection-goal-todo`. Work is isolated on `fix/createcode-recovery-safety`; PRs #54–#58 were not changed. The 136-feature ledger and its backend `Status` values were not edited.

| Finding | Before-fix evidence | Correction and current verification |
|---|---|---|
| New section recovery identity changed with Workspace | Code inspection confirmed the recovery-store ID included `workspace`; after session creation it changed from `pending:<sectionId>` to the managed path. The startup loop rejected any same-section records in different stored Workspaces by throwing out of the whole restore operation. The React recovery fixture now seeds both legacy records plus an unrelated draft and exercises the App restore path. | New writes use the stable `pending:<sectionId>` storage identity while the encrypted payload retains the actual Workspace. Legacy Workspace-keyed records are decoded. Only records with matching draft contents and matching create/prompt idempotency identity are reconciled; the most advanced safe phase is saved under the stable identity before old IDs are deleted. Contradictory records are retained and locked per section, while unrelated drafts continue restoring. The DOM test confirms the recovered session and unrelated draft survive and the legacy duplicate is replaced by one stable record. No unknown operation is replayed. |
| Auto effort prevented New section recovery | A direct recovery test with the UI's `effort: ""` value failed before the correction: decoding returned `null` (`undefined !== ""`). The validator accepted only `low`, `medium`, or `high`, although the UI and prompt API use an empty value for Auto. | Empty Auto effort is accepted for both draft and first-prompt records. The focused recovery suite passes, including draft and `session-created` round trips. |
| Older Run Goal appeared as the current Goal | The before-fix selector (`find` the first non-empty Goal) returned `Older objective` when the newest Run had no Goal; the regression test failed with that observed value instead of `undefined`. | Goal selection now reads only the newest Run by `UpdatedAt`. The focused React DOM test passes; no Goal is rendered when the newest Run has none. Run history remains distinct from structured To-do, for which no API was found. |
| Workspace alias and Shell session binding | Before-fix Go tests reproduced two cases: a `.` path alias returned no temporary owner, and Shell creation for Session B using Session A's temporary Workspace returned HTTP 201 instead of rejection. | Temporary owner lookup now compares resolved filesystem identity, including Windows case aliases where the same directory exists. Shell creation requires any temporary Workspace to match its owning Session and rejects an unbound/mismatched temporary path with 409. The focused store and API tests pass. |

### Workspace access model and remaining acceptance

`/prompt` checks the session against temporary Workspace ownership. Shell creation now enforces the same owner boundary. Files (`/fs`, `/fs/tree`), Git, Changes, and Diff currently receive an explicit `cwd` under the configured server credential and do not carry a caller-session identity in their API contract. They therefore remain server-credential/workspace scoped, not session-ACL scoped; this pass does not claim isolation between sessions for those endpoints. Windows ACL protection is also not proven by the existing `chmod 0700` code. Confirming DACL behavior and enforcing a cross-endpoint session identity contract remain acceptance work, not silently treated as passed.

Windows Wails runtime, native window behavior, DPAPI force-close/restart recovery, separate-user denial, Shell UI delivery, and other prior S9–S12 release gates remain unverified or open. No Windows WebView was launched for this change. The Vite page did render after startup, but its API proxy returned `ECONNREFUSED` for `127.0.0.1:9147`; this confirms only the offline UI shell, not data-backed Goal or New section behavior. GitHub Actions run [39124901036](https://github.com/nemuio-o/createcode/actions/runs/39124901036) still has four jobs that failed before runner steps (`steps: []`); it was not rerun.

Focused local evidence for this follow-up: Frontend recovery and Goal React DOM tests passed 15/15; New section App DOM tests passed 13/13. Go temporary-workspace ownership and cross-session Shell tests passed, along with the existing temporary-session/Prompt isolation tests. The final full frontend, root Go, Desktop Go, race, vet, and build results are recorded in the PR update. Product acceptance remains **incomplete** and release remains **blocked** by Windows WebView/DPAPI, Shell UI execution, the CI runner outage, and the workspace API/ACL boundaries above.

### Final local verification for PR #58 follow-up (2026-10-18)

The final frontend `npm test` passed 115/115, and `npm run check` and `npm run build` passed after the last code edits. Root and Desktop Go tests, vet, and build passed. The CI-D React subset is included in the full frontend suite, and the isolated CI-D Go package run passed for `session`, `terminal`, `gitops`, `approval`, and `run`. Desktop Go race and root `go test -race -count=1 ./...` passed; root `cmd/createcode` race tests completed in 226.575 s. `git diff --check` passed. The tracked 136-feature ledger has no diff. `.vite/` and `docs/createcode-session-log-2026-10.md` are untracked local artifacts and are excluded from the change.

The only browser observation was the disconnected offline shell; no connected UI scenario is claimed. GitHub Actions run [39129334238](https://github.com/nemuio-o/createcode/actions/runs/39129334238) for this HEAD and baseline run [39124901036](https://github.com/nemuio-o/createcode/actions/runs/39124901036) both stopped all four jobs before runner steps (`steps: []`); no retry was made. S1–S12 product acceptance remains incomplete, and release remains blocked by Windows WebView/DPAPI recovery, real Shell UI delivery, CI availability, and the documented server-credential-scoped Files/Git/Changes/Diff endpoints and unproven Windows ACL boundary.

## PR #59 final path and recovery boundary follow-up (2026-10-18)

### Temporary workspace path enforcement

Before-fix tests reproduced an ownership gap: `TemporaryWorkspaceOwner` did not identify an existing child directory as belonging to a temporary workspace. The Shell API accepted a Shell at that child with an ordinary different session (`201`) and with no `SessionID` (`201`). The Prompt API accepted the same child for a different session and for an omitted `SessionID`, invoking the injected executor (`200`). A Windows junction test also showed that `filepath.EvalSymlinks` alone left a junction path unresolved and incorrectly classified an external target as inside the temporary workspace.

Ownership now resolves each existing path component and checks containment using `filepath.Rel` from the resolved workspace root; it does not use string-prefix matching. On Windows, existing components are resolved through `GetFinalPathNameByHandle`, which follows junctions. The Windows test environment did not grant symbolic-link creation privilege, so the tests used actual directory junctions instead. Root, existing child, dot/dot-dot normalization, a sibling with a shared name prefix, Windows casing and slash variants, internal junction, external junction, and a junction followed by `..` are covered. The owner is recognized for the root and descendants, but API scope remains unchanged: a temporary session may Prompt or create a Shell only at its assigned root. A different session or an omitted `SessionID` is rejected for either the root or a descendant. The owner attempting to use a subdirectory is also rejected.

After-fix tests verify: Shell root/child calls from another session and calls without `SessionID` return 409; Prompt root/child calls from another session or without `SessionID` return 409 without invoking the executor; the owning session still works at its assigned root; and the owning session cannot expand access to a child directory.

### Encrypted recovery interruption checks

Injected recovery-store boundaries model a stable-save response lost after durable write, a stable-save failure before durable write, a deletion response lost after durable removal, and partial cleanup failure. The next startup reconciles duplicate IDs by saving the stable record before deletion; a save failure leaves old records intact and locks only that section; unrelated drafts continue restoring. A `needs-verification` operation remains in that phase and no Prompt/session operation is called during recovery. Conflicting records remain unmerged. These tests are mocked recovery API interruption tests, not power-loss or native DPAPI/Wails restart tests.

### Local verification

The before-fix Go tests failed with Shell `201`, Prompt `200` plus executor invocation, and missing child/junction ownership. After the fix, focused ownership and API tests pass. Frontend `npm test` passed 118/118; CI-D React passed 74/74; `npm run check` and `npm run build` passed. Root `go test -count=1 ./...` and `go test -race -count=1 ./...` passed; root vet/build passed. Desktop Go tests, race, vet, and build passed. CI-D Go packages (`internal/session`, `internal/terminal`, `internal/gitops`, `internal/approval`, `internal/run`) passed. `git diff --check` passed.

Windows path and junction tests ran on Windows, but Windows Wails, DPAPI forced-restart recovery, ACL/DACL, and actual Shell UI acceptance remain unverified. No browser-connected API scenario was run. GitHub Actions availability remains unverified because recent runs failed before runner steps. Product acceptance remains incomplete and release remains blocked.

## Home redesign verification (2026-10-24)

Home now presents four interactive status totals, the selected task list, loaded-task completion progress, projects, and news settings. The primary action is New task. Home uses the available content width; opening a project or session restores the saved workspace visibility without unmounting Workspace. Home section visibility and actual DOM order follow saved preferences. Empty, loading, cached, and partially unavailable data have distinct messages; unavailable counts are not presented as zero.

Validation used an isolated local API/SQLite fixture with three projects, four sessions, four runs, one pending approval, and four notifications (three unread). No paid provider or production account was used. Commands ran from `desktop/frontend` unless otherwise stated:

| Check | Result |
|---|---|
| `npm run check` | Passed |
| `npm test` | 149/149 passed, plus the merge-script check |
| `npm run build` | Passed after the final responsive CSS changes |
| `node work/ui-home-20261023/home-check.mjs` from repository root | 23/23 checks passed; no browser page errors or assertion failures. Evidence: `work/ui-home-20261023/home-check-results.json` |
| `go build -ldflags '-H=windowsgui' -o ../work/ui-home-20261023/cc-ui-native-final.exe .` from `desktop` | Passed; local Windows Wails executable opened |

Browser checks covered scoped totals/unread counts, approval/run deduplication, four task filters and keyboard navigation, task/project/new-task navigation, persisted section visibility/order, news settings navigation, cached status failure, initial partial failure, and a successful empty workspace. Light and dark themes were checked at 1440, 1000, 780, 768, 414, 375, and 320px viewport widths with no horizontal overflow or clipped controls/labels. Narrow layouts used the collapsed sidebar; these checks do not establish a released mobile application.

Windows computer-use separately verified the actual Wails Home rendering and switching to Needs attention, showing one approval request and one failed task. Native live updates remained in Connecting state, correctly labelled; successful native SSE delivery is not established by this pass. Browser live updates were connected. Browser-dev intentionally disables secure draft sending, so new-task navigation was verified without submitting a provider task. Production news delivery, notification retention/deletion, real AI/Shell lifetime, forced-restart recovery, and whole-product release acceptance remain outside this Home verification.

## 2026-10-25 Home grid and UI integration

- [x] Home split into Tasks, Needs attention, Notifications, Projects and News widgets; individual Run status replaces project-wide progress.
- [x] Grid order, width, height and visibility editing; save/cancel/reset and per-server local persistence. Browser verified move controls, sizing, visibility, save and reload.
- [x] Sidebar project / working-folder / task hierarchy; explicit association-aware scope. Separate-folder grouping covered by regression tests.
- [x] Single persistent Settings action, matching sidebar toggle icon families, round idle/unread indicators and running animation implementation.
- [x] Browser verified Settings search opens Agents immediately, project tabs scope their data, Editor tabs identify their kind, Git labels and untracked-file content display correctly, search opens the first stored message.
- [x] Standard Home layout fits the measured 1200 x 783 CSS viewport: dashboard clientHeight and scrollHeight both 691; all five widget bounds within the viewport. Long widget contents scroll inside their panels. Narrow workspace measured at 633 CSS px has two columns and reaches the right edge without the former unused column.
- [x] Browser verified unread blue indicators become ordinary round indicators after marking notifications read.
- [x] 160/160 frontend tests passed through node --import tsx --test --test-concurrency=1 using the package test file list; standalone merge check passed; npm run build and git diff --check passed.

Evidence: work/ui-home-20261023/final-ui-tests.log and projectless outputs/home-grid-verified.png. Tests use the isolated local fixture and fake executor. The fixture expired during interruption and was restarted; final browser checks used TestDesktopBrowserHarness4214100673 with 3 projects, 4 sessions and seeded Run/notice records.

Limits: drag/drop is implemented, but automated browser drag did not produce an observable reorder; keyboard/click move controls are verified. Real AI running-to-finished transitions, packaged Wails with this revision, secure draft recovery and remote Git/provider operations were not exercised. Fullscreen fit describes the standard layout, not arbitrary user-expanded widgets or every record displayed simultaneously.

## 2026-10-26 Widget library integration

- [x] Added Recent sessions, Active and waiting, My note, Git changes and Storage; 11 widget types in total. New widgets are opt-in and preserve existing layouts.
- [x] Browser verified selecting all five additions, adjusting widths, saving and reloading the layout, and persisting a note. Temporary test note cleared afterwards.
- [x] Browser verified project-scoped session shelf and Run counts, Resume opening the matching conversation, two Git changes (modified/untracked), and measured storage values (572 KiB DB, 235 B message content).
- [x] Browser checked 320, 375, 414 and 768 CSS px with collapsed sidebar: document and widget scroll widths did not exceed client widths. At 1440 x 940 the six selected widgets fit in two rows; long content scrolls inside widgets.
- [x] npm run build passed; 172/172 frontend tests passed using the package-listed test files; standalone merge check and git diff --check passed.

Evidence: work/ui-home-20261023/widget-library-tests.log; projectless outputs/home-tools-verified.png and outputs/home-design-library.md. Verification used the isolated local fixture and synthetic Run records, not paid providers. This does not establish native packaged-app behavior for the new widgets. The 52-candidate design draft remains a source of future options, not a claim of 52 implemented widgets.

## 2026-10-26 Functional varied widget additions

- [x] Added Quick actions (launchpad/command list), Run timeline (day-grouped rail/time ledger), and My checklist (paper-style direct editing). Home now has 14 opt-in widget types; prior layouts retain their settings.
- [x] Checklist adds, toggles and removes individual items; true completed/total progress and per-server local persistence; read failures prevent overwriting and save failures retain visible changes with retry.
- [x] Run timeline opens the matching session and displays each Run once at its latest recorded update, without fabricating intermediate steps or progress.
- [x] Browser verified launcher project/new-task navigation; timeline session navigation; checklist add/toggle/remove/reload; view choice save/reload; 320/375/414/768 CSS px without document or widget horizontal overflow.
- [x] npm run check and npm run build passed. Focused Home suite: 27/27 passed across homeLayout, HomeGrid, HomePersonal, HomeVisuals, HomeDeveloper and homeModel. git diff --check passed.

Browser evidence: projectless outputs/home-new-parts.png. Final browser check used http://127.0.0.1:5183/ with an isolated synthetic fixture after the shared 5173 URL changed to another app. Initial dark-theme behavior and final light-theme layout were observed. Secure draft sending remains disabled in browser development, so launcher validation ends at the new-task screen. Packaged native behavior has not been validated for these additions.

## 2026-10-27 Non-Home review and fixes

- [x] Relative-period search reuses the original time boundary for cursor pagination. F3/Shift+F3 respects the selected result and starts backward at the last hit. Copy filters keeps the resolved boundary and omits the paging limit.
- [x] Search opens a matching tool-result disclosure without unfolding unrelated assistant tool calls. The attachment input does not submit during IME composition.
- [x] Modal dialogs own Escape; closing an app tab returns focus to the actual selected survivor, including after an asynchronous draft save. Active tabs are brought into view on selection and strip resizing.
- [x] Narrow conversation toolbars wrap, the session-search control remains visible, and expanded folder chevrons indicate their state.
- [x] Browser with isolated local fixture verified Settings Escape, backward result navigation, 50-to-55 relative-period pagination, tab close focus, folder opening and file display. Conversation widths 320, 375, 414 and 768 CSS px had no document/composer horizontal overflow. Dark desktop workspace and narrow composer screenshots: projectless outputs/nonhome-workspace-review.png and outputs/nonhome-narrow-composer.png.
- [x] npm run build and 45 focused SearchView/Conversation/App tests passed; 15 Workspace tests passed separately before the final App/search refinements. git diff --check passed with line-ending warnings.

Limits: Real Windows IME input, secure draft sending, packaged Wails for this revision, live providers and remote Git/Shell effects were not exercised. The targeted synthetic test fixture and browser-development environment do not establish whole-product acceptance.

## 2026-11-04 Run detail UI follow-up

- [x] Added a per-Run Details control to conversation Run history. Expanding it lazily requests the authenticated Run detail endpoint and displays duration, intent outcomes, and pending count. Tool arguments are not rendered; a positive pending count is called out for review.
- [x] Frontend component tests cover lazy loading, populated operation outcomes, pending count, failure messaging, and retry. The full suite passed 358/358; `npm run check` and `npm run build` passed.
- [x] Isolated Codex IAB verification used a test-only seeded eligible failed Run plus a local fake executor. After Resume goal completed the child, Details rendered its duration, 0 tool operations, and pending=0. The browser fixture had no tool intents, so populated operation rows are component-tested only. No real provider was called.
- [x] Root cause narrowed for the two HTTP 500 `git failed` logs: the exact detail is emitted only by `/changes` and `/diff`; Home starts both requests together, and smoke teardown closes active client connections. Teardown cancellation is therefore the high-confidence explanation, though the logs did not tag each request path. The handlers now suppress canceled requests before/after running Git. Focused regression plus normal Git endpoint and non-Git workspace tests passed.
- [ ] Git UI acceptance remains open: the isolated browser harness was not rerun after this fix, and packaged Wails remains unverified.

Limits: this establishes the browser-development UI path against the isolated API harness, not packaged Wails/WebView, native recovery, or a real-provider Run. The wider S9 task-center requirements remain open; see `docs/autonomy/SURFACE_AUDIT.md` and `docs/archive/createcode-release-roadmap-2026-10.md`.

## 2026-10-27 Japanese interface option

- [x] Added a device-local English/Japanese language preference under Settings > Appearance > Language. The preference applies immediately, survives reload, updates document language and other tabs, and reports save failure while retaining the current selection.
- [x] Added Japanese labels to Home and its customization, navigation, conversation and approval controls, search, Settings, Files, Git, Diff and Shell. User-authored messages, code, paths, logs, model names and server-provided error text are not rewritten.
- [x] Isolated browser verified English → Japanese → reload → English → reload → Japanese; Home customization, Settings storage, conversation, search filters, Files, Git and empty Shell render Japanese. A conversation draft remained unchanged across a language switch; the synthetic draft was then cleared.
- [x] Full frontend suite: 192/192 passed, including merge check, with focused tests run again after final text adjustments (26/26 and 16/16). Final npm run build passed; Vite warned that a minified application chunk is slightly above 500 kB. git diff --check passed with line-ending warnings.

Evidence: projectless outputs/japanese-language-settings.png; work/ui-home-20261023/japanese-ui-tests.log, japanese-ui-last-tests.log and japanese-ui-finish-tests.log. The browser used a synthetic local fixture. Browser-native real IME, packaged Windows Wails, real provider interaction and every exceptional error message were not verified in this pass.

## 2026-10-28 Mode safety and composer guidance

- [x] Ask, Plan, and Architect no longer inherit arbitrary configured HTTP tools; regression tests retain `update_plan` while excluding mutators and unknown-effect integrations. Build retains the configured tools.
- [x] New-task and existing-session composers show concise localized mode names and a selected-mode explanation, including project-file changes and additional approval expectations. The explanation is associated with its selector for assistive technology.
- [x] Full frontend suite passed 215/215, the four affected Go packages passed, TypeScript check and frontend production build passed. Build still reports the existing 518 kB main-chunk advisory.

Limits: mode UI tests used the isolated React DOM app and mocked API; a connected packaged Wails session/provider flow was not tested. Native offline diagnostics were enabled and disabled in the repo-built Wails app, which retained one transport-failure record. Launching the installed CreateCode executable was blocked by Computer Use product policy. OpenCode inspection and migration were not performed.

## 2026-10-30 Browser GUI follow-up

- [x] Settings > MCP and plugins displayed the isolated MCP/plugin fixture; trust toggles round-tripped. Shell accepted one marker command, and the exact marker was written once.
- [x] Run lifecycle E2E passed: browser cancellation appeared once after SSE reconnection using `Last-Event-ID`; the Run state and event history were checked against the local API.
- [x] Notification-during-Run E2E passed: a real pointer click in the floating notification popover marked the completion notice read while a separate Run remained `running`; the read endpoint returned 200 and the Run was explicitly stopped during cleanup.
- [x] Fixed the popover's outside-click detection to use the event composed path. The old ref-based check could receive a null anchor while the event path was inside the popover, closing it before the notification click handler ran.
- [x] Frontend `npm run check` passed and `npm test` passed 213/213; `node --check` passed for both E2E scripts and `git diff --check` passed.

Screenshots (local verification output, not tracked in the repository): `work/ui-e2e/2026-10-30/` (settings extensions, Shell input, Run running/cancelled, notification unread/read). All browser checks used Chromium, a disposable workspace/database, a local fake executor and loopback services; no provider credentials were read. Packaged Wails/WebView and native window interactions were not covered by this pass.

## 2026-10-30 Responsive GUI screenshot review

- [x] Chromiumでホーム9枚、会話11枚、設定6枚を撮影し、26枚すべてを視覚確認。計測ではページ横スクロール0、未処理JavaScript例外0。
- [x] 画面ごとにサイドバー展開/折りたたみ、作業パネル表示と複数幅、320〜1920pxのviewportを比較。
- [x] 設定画面は320〜1440pxでviewport内に収まる。問題として、320pxでホーム・会話が狭すぎる、768pxで会話本文が288pxとなりタイトルが一文字折返しする、作業パネル幅の設定値と実幅が一致しない点を記録。

画像・詳細評価: `docs/archive/createcode-responsive-ui-review-2026-10-30.md` と `work/ui-e2e/2026-10-30/responsive-review/`（ローカル検証の出力。リポジトリでは追跡しない）。

制限: Chromiumの隔離ローカル環境のみ。Wails/WebView2・OSスケーリング・実プロバイダーは未検証。今回コード修正は含まない。

## 2026-11-04 bounded goal and retry follow-up

- New Section and existing-session composers now expose collapsed Goal and automatic-continuation fields. Continuation is opt-in, requires a goal and completion check, and is limited to 2–100 turns. New Section encrypted recovery preserves the fields; an active Run locks edits.
- A connected Codex browser harness verified both composer surfaces and submitted a two-turn plan to a local fake runner. That harness replaces the async executor, so the browser pass did not exercise production `runPromptCore`, multi-turn continuation, or async plan persistence. A focused production-handler test separately verifies goal metadata persistence. Packaged Wails is unverified.
- Completion-check commands execute as shell with the application's OS permissions and without tool approval. Direct external paths are now rejected during CLI/API admission and again by the evaluator. This is best-effort path inspection, not an OS sandbox; dynamic paths, network access, and other process-level effects remain possible. Do not treat ID17 as fully accepted.
- `CREATECODE_RETRIES` defaults to 0 and is capped at 3 retries per model. Retry state now resets after each successful provider response. Fallback switches once and has its own bounded retries; an ambiguous transport error can still repeat a billable inference, and transient/permanent errors are not classified separately. Local fake-completer and environment tests cover the count, fallback, rate-limit backoff, cancellation, and usage-unknown behavior.
- Focused core, agent, and API Go tests, `npm run check`, `npm run build`, and `git diff --check` passed. Vite retains the existing 535.46 kB HomeDashboard chunk advisory. No full suite, Race job, real provider, or packaged Windows verification was run in this slice.
- Feature ledger rows 15–17 and 19–20 are assessed for implementation and API wiring; behavior remains partial. The backend Status column is unchanged.

## 2026-11-04 inference budget readout

- [x] Settings > Models now displays the resolved token stop threshold and executed-tool/agent-turn cap, including server-side configuration sources and the possibility that an admitted provider response exceeds the token threshold.
- [x] ModelsOverview component tests (3/3), `npm run check`, and `npm run build` passed. The Vite build retains the existing 535.46 kB HomeDashboard chunk advisory.
- [ ] Standalone browser visual acceptance and packaged Wails acceptance remain open; this update is React DOM/component evidence only. No provider was contacted and no Race job was started.
