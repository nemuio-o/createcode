# 機能監査 C: GAP-32〜43 + RV-01〜12 + RM 系（2026-10-25）

## 監査条件

- Worktree: `C:\src\cc-nonui\audit-c`
- Branch: `unit/audit-c`
- HEAD: `df2a377d0e8724476bd99fa54af7511cc6a2dd71`
- Tree: `7ba7a4aa27e73549747590c27302b66726fe55e8`
- Toolchain: Go 1.27.0 windows/amd64
- 制約: ドキュメントのみ、コード変更なし、外部ネットワーク・GUI なし、単体テストのみ（全体スイートなし）
- UI (`desktop/**`, `docs/createcode-ui-acceptance-2026-10.md`) は対象外。

判定は「公開経路から到達でき、テストで固定」を実装、「部品のみ／本番未配線／主要ケース未対応」を部分、
コード不存在を無し、外部必須を未確認、非目標・UI・D6 待ちを対象外とした。sandbox は強制できるものだけを
実装として扱い、強制できないものを実装に数えていない。

## 判定サマリ

| 判定 | 件数 | ID |
|---|---:|---|
| 実装 | 14 | GAP-32, GAP-33, GAP-38, GAP-40, GAP-42, GAP-43, RV-01, RV-02, RV-03, RV-10, RV-11, RV-12, RM-P3, housekeep |
| 部分 | 6 | GAP-34, GAP-35, GAP-37, RV-04, RV-08, RV-09 |
| 対象外 | 1 | GAP-36 |
| 合計 | 21 | |

G-PB ゲート 12 件は別表。ゲート機構自体は実装済みだが、現 HEAD の `createcode gate list` は
全 12 件 `unverified`（G-PB-07/08/12 に旧 HEAD `b598044` の記録のみ）。

## 機能別監査

| ID | 判定 | 到達経路 | 根拠（file:line） | テスト（file:line） | メモ |
|---|---|---|---|---|---|
| GAP-32 SSH | 実装 | エージェントの `remote_exec` ツール。既定レジストリのみで read-only には出さない | `internal/tool/defaults.go:25`、`internal/tool/remote_exec.go:26,30`、`internal/remote/runner.go:33,132,173`、`internal/remote/config.go:54,88` | `internal/remote/remote_test.go:106`、`internal/tool/remote_exec_test.go:14` | 実ホスト未使用（フェイク ssh/scp）。`CopyTo/CopyFrom` はパッケージ API のみでツール未公開。Windows リモートの引用規則は未対応。承認・deny_cmd・別名完全一致は効く |
| GAP-33 共有リンク | 実装 | `createcode share create/list/revoke`、`GET/POST /api/v1/shares`、公開 `GET /share/{token}` | `cmd/createcode/share.go:13`、`cmd/createcode/serve.go:391-393,939`、`cmd/createcode/serve_share.go:16,27,51,116`、`internal/share/share.go:202,244,375` | `internal/share/share_test.go:43`、`cmd/createcode/serve_share_test.go:57,143,188` | 32 byte token、TTL 7〜30 日、期限切れ 410、失効 404、マスクあり。公開パスは 1 セグメントのみ。UI の共有ボタンは対象外 |
| GAP-34 sandbox | 部分 | `createcode sandbox list/run` | `cmd/createcode/main.go:2497,2567`、`internal/sandbox/run_windows.go:27,64,116,191`、`internal/sandbox/sandbox.go:90,154` | `internal/sandbox/run_windows_test.go:50,88,107,125,213`、`internal/sandbox/sandbox_test.go:35` | **強制**: Windows Job Object の寿命（KILL_ON_JOB_CLOSE）・プロセスメモリ上限・CPU ハードキャップ、env allowlist、timeout/cancel 時のジョブ終了。**非強制**: 書込/読込の FS 隔離（書込は `inspect_dirs` 指定時のみ実行後検査）、`deny_read_dirs`（警告のみ）、ネットワーク遮断。Linux はコードパスのみで実機未検証。bash ツールとは未統合 |
| GAP-35 GitHub flow | 部分 | CLI `issue/pr/ci`、HTTP `/api/v1/github/*` | `cmd/createcode/main.go:3452,3576,3718`、`cmd/createcode/serve.go:579-587`、`internal/github/github.go:193,216,246,295,308,356,399` | `internal/github/github_test.go:183,212,233,330,416`、`cmd/createcode/serve_github_test.go:25`、`cmd/createcode/pr_test.go:9` | PR/issue/run の閲覧・review/fix プロンプト・PR 作成はある。**mention 起点・webhook・PR 起点の自動実行は無い**。`git grep` 上も mention/webhook は通知用 Slack だけ。パリティ台帳が参照する unit ドキュメントは存在しない |
| GAP-36 テレメトリ | 対象外 | なし（非目標） | `docs/archive/createcode-feature-parity-2026-10-24.md:148,252`、`docs/archive/createcode-release-roadmap-2026-10.md:290` | なし | D5「v1 は収集しない」。`git grep -i telemetry` に実装なし。ローカルログと手動添付のみ |
| GAP-37 承認モード | 部分 | CLI の承認プロンプト、`.createcode/permissions` / `CREATECODE_ASK`、`--yes` | `internal/approval/policy.go:53,326,364`、`cmd/createcode/main.go:549,864,2937` | `internal/approval/policy_test.go:181,197`、`internal/approval/approval_test.go:10,22` | ask（対話）と bypass（`--yes`→`Auto`）はある。**classify モードは無い**。3 モード切替ではなく既存 policy の延長。パリティ台帳が参照する unit ドキュメントは存在しない |
| GAP-38 ask_user | 実装 | `ask_user` ツール + CLI stdin + serve `GET /api/v1/questions` / `POST /api/v1/questions/{id}/answer` | `internal/tool/ask_user.go:78,87,112`、`internal/tool/defaults.go:38,57`、`cmd/createcode/main.go:833,2910`、`cmd/createcode/serve.go:595-596`、`cmd/createcode/serve_questions.go:49,106,157` | `internal/tool/ask_user_test.go:52,75,91,106`、`cmd/createcode/serve_questions_test.go:25,54`、`cmd/createcode/wiring_test.go:158` | run/chat/serve は回答可能。`run --json`、CLI 単体の scheduled/parallel/queue は明示 unavailable。pending はメモリのみ |
| GAP-40 画像リサイズ | 実装 | `attach.LoadImages` 経由（`run/chat --image`、serve attachments） | `internal/attach/resize.go:15,43`、`internal/attach/images.go:30,84`、`cmd/createcode/main.go:787,2879`、`cmd/createcode/serve.go:2759` | `internal/attach/resize_test.go:57,65,80,151`、`cmd/createcode/wiring_test.go:35` | PNG/JPEG を長辺 1568px に縮小（`CREATECODE_IMAGE_MAX_DIM`、0 で無効）。GIF/WebP は無変換。旧 unit ドキュメントの「テストからのみ」は現状と不一致（下記） |
| GAP-42 知識検索 | 実装 | `knowledge_search` ツール（既定・read-only 両方） | `internal/knowledge/knowledge.go:43,140`、`internal/knowledge/search.go:12,20`、`internal/tool/knowledge_search.go:17`、`internal/tool/defaults.go:41,57` | `internal/knowledge/knowledge_test.go:33,125,143`、`internal/tool/knowledge_search_test.go:12,92` | ローカル BM25。外部バックエンドは `Searcher` インターフェースのみで実装なし（設計どおり）。HTTP API/UI 導線なし |
| GAP-43 検索アダプタ | 実装 | `CREATECODE_SEARCH_PROVIDER` / `tools.json` → `websearch` | `internal/search/search.go:41,66,78,431,521`、`internal/tool/websearch.go:19`、`internal/tool/defaults.go:43,58` | `internal/search/search_test.go:136,636,694,728,761,783` | Serper と DeepSeek を追加。実エンドポイントへの通信は未実施（httptest のみ）。DeepSeek Fetch / `need_content` / localization は未対応 |
| RV-01 Web 取得 | 実装 | `webfetch` ツール | `internal/tool/webfetch.go:20,33,37,122,139`、`internal/netguard/netguard.go:55,114,161`、`internal/tool/defaults.go:31,57` | `internal/tool/webfetch_test.go:28,58,102,128,154,170` | 20 秒、2MB/5MB 上限、HTML→text、承認要、SSRF 二重検査。実ネットワークと CLI 承認 UI は未検証 |
| RV-02 Web 検索 | 実装 | `websearch` ツール。プロバイダ未設定なら非登録 | `internal/tool/websearch.go:14,19`、`internal/tool/defaults.go:43-45,58-60`、`internal/search/search.go:41` | `internal/tool/websearch_test.go:32,64,74,85,102`、`internal/search/search_test.go:417,445` | exa/tavily/brave/serper/searxng/deepseek。実キーでの疎通なし |
| RV-03 TODO/計画 | 実装 | `update_plan` ツール + serve の `plan` イベント永続化 | `internal/tool/plan.go:31,40`、`internal/core/registry.go:50,52`、`cmd/createcode/serve.go:4989-4994` | `internal/tool/plan_test.go:13,49,93,103` | TodoCard の UI 表示は対象外。serve の plan イベント配線はコード確認のみで統合テストは無い。`/tools` 以外の一部一覧経路は `DefaultRegistry` 直呼びで plan が出ない既知の制約 |
| RV-04 手動コンパクト | 部分 | `POST /api/v1/sessions/{id}/compact`（`focus` 任意） | `cmd/createcode/serve.go:485,3161,3218`、`internal/session/compact.go:22,61` | `cmd/createcode/compact_test.go:39,98`、`internal/session/compact_test.go:74,112` | API と非破壊 compaction 履歴は実装・テスト済み。**`/compact` コマンド（CLI/UI slash）は無い**。UI 導線・CLI chat 適用は対象外 |
| RV-08 MCP OAuth | 部分 | MCP HTTP の 401→保存トークンで再試行、OAuth ライブラリ | `internal/mcp/oauth.go:110,617,660`、`internal/mcp/http.go:216,229`、`cmd/createcode/mcp.go:42-48` | `internal/mcp/oauth_test.go:153,264,349,409` | discovery/DCR/PKCE/refresh は実装・テスト済み。**オペレーターが `Authorize` を起動する CLI/HTTP 導線が無い**（mcp サブコマンドは list/trust/enable/disable のみ）。トークンは平文 JSON + 0600/ACL で DPAPI ではない。外部認可サーバー未使用 |
| RV-09 ネイティブ provider | 部分 | `provider.ForModel` → run/serve の主要経路 | `internal/provider/factory.go:16-25`、`internal/provider/anthropic.go:194`、`internal/provider/gemini.go:201`、`cmd/createcode/auth.go:11`、`internal/config/secrets.go:130,150` | `internal/provider/anthropic_test.go:28`、`internal/provider/gemini_test.go:42`、`internal/provider/factory_test.go:5`、`cmd/createcode/auth_test.go:21` | Anthropic/Gemini のネイティブ実装と配線は実装・テスト済み。**DPAPI 暗号化と `auth login` 相当は無い**。`auth set` は 0600 + Windows ACL の平文 JSON。実プロバイダ未使用 |
| RV-10 headless JSON | 実装 | `createcode run --json` | `cmd/createcode/main.go:496,551` | `cmd/createcode/run_json_test.go:17,42`、`cmd/createcode/auto_continue_test.go:20` | stdout に 1 JSON、失敗時も JSON + 非 0。`--output-format` / jsonl / JSON Schema は未実装（v1.1 扱い） |
| RV-11 作業ディレクトリ外 | 実装 | `run --add-dir DIR`、`CREATECODE_ALLOW_DIRS` | `cmd/createcode/main.go:683,810`、`internal/tool/workspace.go:67,80,192` | `internal/tool/workspace_roots_test.go:39,88,153`、`cmd/createcode/attach_test.go:9` | 明示ルートのみ許可、symlink/`..` 逸脱拒否、不正 env は fail-closed。**パリティ台帳が挙げる設定 `external_directory` は無い**。UI 導線・外部ルートへの checkpoint/deny 適用は未対応 |
| RV-12 画像入力 | 実装 | `run/chat --image`、`POST /api/v1/attachments/render` の `images` | `internal/attach/images.go:30,84`、`cmd/createcode/main.go:787,2879`、`cmd/createcode/serve.go:2759`、`internal/provider/factory.go:16` | `cmd/createcode/wiring_test.go:35,77,123,233`、`internal/attach/images_test.go:27` | provider の parts 配列まで配線済み。ローカル fake provider のみ。セッション DB には画像を保存しない。UI 貼り付け導線は対象外 |
| RM-P3 診断 API | 実装 | `createcode doctor --json`、`GET /api/v1/diagnostics`（`?format=text`） | `cmd/createcode/serve_lifecycle.go:48`、`cmd/createcode/serve_diagnostics.go:14,25`、`internal/apiroutes/routes.go:154`、`internal/diagnostics/checks.go:27-36` | `cmd/createcode/serve_diagnostics_test.go:14,85,113`、`cmd/createcode/doctor_test.go:10`、`internal/diagnostics/diagnostics_test.go:26,42,281` | 10 チェック、5 秒/20 秒上限、秘匿マスク、GET=read。fail は workspace 書込不可系のみ |
| housekeep | 実装 | `createcode housekeep [--dry-run] [--yes]`、`POST /api/v1/housekeeping` | `cmd/createcode/housekeep.go:11,29,64`、`cmd/createcode/serve_housekeeping.go:13,51`、`internal/apiroutes/routes.go:59`、`internal/retention/retention.go:215` | `cmd/createcode/housekeep_test.go:26,74`、`cmd/createcode/serve_housekeeping_test.go:15`、`internal/retention/retention_test.go:57,151,205,288,363,385` | bgjobs/shares/knowledge/audit/update-cache の 5 対象。dry-run 非削除、`--yes` 必須、write scope。定期実行なし。監査ログは basename 一致と current 保護あり |

## G-PB ゲート

`go run ./cmd/createcode gate list --json`（HEAD `df2a377`）の結果は **12 件すべて `unverified`**。
`docs/gates/G-PB-07.json` に 1 件、`G-PB-08.json` に 1 件、`G-PB-12.json` に 2 件の履歴があるが、
いずれも `b598044` に固定されており、現 HEAD では `StatusAt` が一致しない。したがって現 HEAD の
ゲート status は pass ではない。

| Gate | 対応 | 現 HEAD status | 根拠・理由 |
|---|---|---|---|
| G-PB-01 | RV-01 | unverified | 実装はあるが、実ネットワーク・SSRF 実証・承認フローの同一 HEAD 証拠なし |
| G-PB-02 | RV-02 | unverified | 実プロバイダキーでの疎通なし。実装は条件付き登録で確認済み |
| G-PB-03 | RV-03 | unverified | ツールと plan イベントは実装。TodoCard UI 接続が未実施 |
| G-PB-04 | RV-04 | unverified | API のみ実装。`/compact` コマンドと focus の E2E 証拠なし |
| G-PB-05 | RV-06 | unverified | UI（`@` メンション/ファイルツリー）は対象外 |
| G-PB-06 | RV-07 | unverified | UI（OS 通知/トレイ）は対象外 |
| G-PB-07 | RV-10 | unverified | `b598044` で pass 記録あり。現 HEAD では再記録なし。`--output-format`/jsonl は未実装 |
| G-PB-08 | RV-11 | unverified | `b598044` で pass 記録あり。現 HEAD では再記録なし。`external_directory` 設定は未実装 |
| G-PB-09 | RV-05 | unverified | Plan 承認→build 遷移は UI 前提で未実施 |
| G-PB-10 | RV-08 | unverified | OAuth ライブラリのみ。Authorize 導線・DPAPI・外部認可サーバー未検証 |
| G-PB-11 | RV-09 | unverified | native provider は実装。DPAPI/認証保存と実プロバイダ未検証 |
| G-PB-12 | RV-12 | unverified | `b598044` で pass 記録あり。現 HEAD では再記録なし。ローカル fake provider のみ |

## 報告と実装が違うもの

1. **GAP-35 と GAP-37 は台帳で実装扱いだが、unit ドキュメントが存在せず、コードも主要部分が無い。**
   `docs/archive/createcode-feature-parity-2026-10-24.md:43-44` は `gap-35-github-flow-2026-10-24.md` と
   `gap-37-approval-modes-2026-10-24.md` を参照するが、`docs/autonomy/units/` に両ファイルは無い。
   `docs/autonomy/parity-loop-2026-10-24.md:221` は GAP-35/37 を「実装した非UI単位」に含めるが、
   integration 1〜4 のマージ一覧に `unit/github` / `unit/approval` は無い。コードも GAP-35 は
   mention/webhook/PR 起点実行が無く（`cmd/createcode/serve.go:579-587` は閲覧・プロンプト生成のみ）、
   GAP-37 は classify モードが無い（`internal/approval/policy.go:326` は ask ルールのみ）。
2. **RV-08 は「MCP OAuth 実装」と要約されるが、利用者が認可を開始できない。**
   `docs/autonomy/parity-loop-2026-10-24.md:114` 自身が「CLI/UI からの `Authorize` 起動導線が未実施」と
   書いており、`cmd/createcode/mcp.go:42-48` に login/authorize は無い。401 後の自動再試行と保存済み
   トークンの利用だけが動く。DPAPI も無く、`internal/mcp/oauth.go:617` は平文 JSON を 0600 で保存する。
3. **RV-09 は native provider と認証保存を一括で扱うが、認証保存は DPAPI ではない。**
   `docs/archive/createcode-feature-parity-2026-10-24.md:117` は DPAPI と `auth login` を要求するが、
   `cmd/createcode/auth.go:11` は `set/list/remove` のみで login が無く、`internal/config/secrets.go:130,150`
   は平文 JSON + 0600/ACL。`docs/autonomy/parity-loop-2026-10-24.md:128` も DPAPI 未実施を認めている。
4. **RV-04 は `/compact` コマンドを含むが、コマンドは無い。**
   `docs/archive/createcode-feature-parity-2026-10-24.md:112` は `/compact` + API を要求するが、実装は
   `POST /api/v1/sessions/{id}/compact`（`cmd/createcode/serve.go:485`）のみ。`/compact` 文字列は
   `cmd/createcode` に存在しない。final-verification が G-PB-04 を unverified としているのは整合的。
5. **RV-11 は設定 `external_directory` を含むが、実装は CLI/env のみ。**
   `docs/archive/createcode-feature-parity-2026-10-24.md:119` は `--add-dir` / 設定 `external_directory` を要求する。
   `--add-dir`（`cmd/createcode/main.go:683`）と `CREATECODE_ALLOW_DIRS`（`internal/tool/workspace.go:67`）
   は動くが、`git grep external_directory` は空。G-PB-08 の pass は CLI 配線のソース確認に留まる。
6. **GAP-40 の unit ドキュメントは「LoadImages はテストからのみ」と書くが、現在は本番配線済み。**
   `docs/autonomy/units/gap-40-image-resize-2026-10-24.md:46` は未配線としているが、
   `cmd/createcode/main.go:787,2879` と `cmd/createcode/serve.go:2759` が `attach.LoadImages` を呼ぶ。
   その後の wiring 単位で解消済みであり、GAP-40 の記述が古い。
7. **G-PB-07/08/12 の pass は旧 HEAD の証拠であり、現 HEAD の pass ではない。**
   `docs/autonomy/units/final-verification-2026-10-25.md:92-97` は `b598044` の status を記録し、
   同ファイル `:110-114` が same-HEAD の注意を書いている。現 HEAD `df2a377` の `gate list` は全件
   `unverified` であり、リリース判定には再記録が必要。

## 未確認・対象外の理由

- **GAP-36（テレメトリ）**: D5 で「v1 は収集しない」と決定済み（`docs/archive/createcode-release-roadmap-2026-10.md:290`）。
  コードにもテレメトリ送信は無く、非目標として対象外。
- **外部ネットワーク・実プロバイダ**: RV-01/02/08/09/43 は実 URL・実 API キー・外部認可サーバーを
  使っていない。制約（外部ネットワーク禁止）により未確認。httptest/フェイクのみ。
- **UI**: RV-05/06/07、GAP-35 の UI 側、GAP-38 の UI 回答画面、GAP-40 の貼り付け導線、GAP-42 の UI は
  `desktop/**` 対象外。G-PB-03/05/06/09 が unverified な主因。
- **sandbox の非強制領域**: 書込/読込の FS 隔離、`deny_read_dirs`、ネットワーク遮断は実装されていない。
  Windows Job Object の強制（寿命・メモリ・CPU）と env allowlist のみ実装。Linux はビルド・単体テストのみで
  実機実行していない。
- **SSH**: 実ホスト・実鍵・known_hosts 運用は未確認。フェイク ssh/scp のみ。
- **GitHub mention**: webhook/認証/実リポジトリでの mention 実行は未確認。コード自体が無い。
- **G-PB**: 12 件すべて現 HEAD で unverified。旧 HEAD の 3 件 pass は履歴として残るが、現 HEAD の
  リリース判定には使えない。
- **画像の上限**: `provider.MaxImageBytes`（10 MiB）を超える画像はリサイズ前に拒否される。
  EXIF/ICC 保持、GIF/WebP 縮小は未対応。

## 次に直すべき上位3件

1. **RV-08（G-PB-10）: MCP OAuth のオペレーター導線とトークン保護。**
   `mcp login` / `authorize`（または HTTP 導線）を追加し、`ErrOAuthRequired` から実際に認可を開始できる
   ようにする。併せて DPAPI または同等の OS 保護を入れ、平文 JSON 保存を止める。外部認可サーバー 1 本で
   G-PB-10 の証拠を取る。
2. **RV-09（G-PB-11）: DPAPI と `auth login` 相当の実装、または要件の明示的格下げ。**
   native provider は動いているため、残りは認証保存。DPAPI を実装するか、パリティ台帳の要求を
   「0600 + ACL」に訂正して G-PB-11 の受入条件を再定義する。実プロバイダ 2 系で証拠を取る。
3. **GAP-35/GAP-37 の台帳と実装の整合。**
   GAP-35 は GitHub mention/PR 起点の実行経路（webhook またはポーリング）と unit ドキュメントを追加する。
   実装しない場合はパリティ/ループ台帳から「実装済み」を撤回する。GAP-37 も classify モードを実装するか、
   ask/bypass のみと明記して台帳を訂正する。どちらも「報告と実装が違う」状態を残さないことを優先する。

補足（上位3件の次）: G-PB-07/08/12 は現 HEAD で再記録する。RV-04 の `/compact` と RV-11 の
`external_directory` は、それぞれ CLI/設定の受け口を追加するか、パリティ要件を Narrow する。

## 実行した検証

すべて worktree ルート、Go 1.27.0 windows/amd64。全体スイートは実行していない。

```text
go test ./internal/remote ./internal/share ./internal/knowledge ./internal/search ./internal/diagnostics ./internal/retention ./internal/gates ./internal/attach ./internal/session ./internal/provider ./internal/github ./internal/approval -count=1 -timeout=180s
-> 全パッケージ ok（internal/session 54.271s を含む）

go test ./internal/sandbox -count=1 -timeout=180s
-> ok 5.384s

go test ./internal/tool -run "TestWebFetch|TestUpdatePlan|TestAskUser|TestKnowledgeSearchTool|TestRemoteExec|TestSearchTool" -count=1 -timeout=180s
-> ok 2.229s

go test ./internal/mcp -run "TestOAuth" -count=1 -timeout=180s
-> ok 1.974s

go test ./cmd/createcode -run "^(TestRunJSON|TestRunJSONAutoContinueEvents|TestCompactEndpointUsesCompactedHistory|TestCompactErrors|TestDiagnosticsEndpoint|TestDiagnosticsEndpointRequiresReadScope|TestDiagnosticsEndpointTextFormat|TestHousekeepingEndpoint|TestServeShareExpired|TestServeShareInvalidTokenAndScopes|TestServeShareLifecycle|TestGitHubBranchEndpoint|TestGitHubEndpoint|TestGithubEndpoints|TestGithubRunsUsesRunner|TestRouteTableMatchesRegistration|TestOpenAPISync|TestRunImageErrors|TestRunImagePartsReachProvider|TestAttachmentsRenderImageParts|TestChatImagePartsReachProvider|TestScheduledPromptUsesServeQuestionChannel|TestRunIncludeErrors)$" -count=1 -timeout=300s
-> ok 33.295s

go run ./cmd/createcode gate list --json
-> 12 gates、全件 unverified。records: G-PB-07=1, G-PB-08=1, G-PB-12=2、他 0

git grep -n -i -E "telemetry|analytics|sentry|otel" -- "*.go"
-> 実送信コードなし（cmd/ci の writeNoteLog のみ無関係に一致）

git grep -n -E "external_directory|classify.*approval|approval.*classify|mention" -- "*.go"
-> external_directory / approval classify / mention の実装なし（テストの文言一致のみ）
```

## 完了報告サマリ

- 判定内訳: 実装 14、部分 6、対象外 1（G-PB 12 件は別表、現 HEAD 全件 unverified）
- 報告と実装が違うもの: GAP-35/37 の台帳先行、RV-08 の Authorize 導線欠落、RV-09 の DPAPI 欠落、
  RV-04 の `/compact` 欠落、RV-11 の `external_directory` 欠落、GAP-40 の古い未配線記述、
  旧 HEAD の G-PB pass。
- 上位3件: RV-08 の OAuth 導線/DPAPI、RV-09 の DPAPI/auth login、GAP-35/37 の実装または台帳訂正。
