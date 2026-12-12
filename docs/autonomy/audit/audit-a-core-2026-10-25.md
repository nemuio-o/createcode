# 機能監査 A: GAP-01〜17（コアエージェント基盤）

- 実施日: 2026-10-25
- 対象: `unit/audit-a` worktree、HEAD `df2a377`（base `df2a377`、`origin/master` と同一）
- 方針: 監査のみ。コード変更なし。判定は「名前の有無」ではなく「公開経路から到達できるか」と「テストで挙動が固定されているか」で行う。
- 参照: `docs/archive/createcode-feature-parity-2026-10-24.md` §1/§1.1、`docs/autonomy/parity-loop-2026-10-24.md`、各 `docs/autonomy/units/*.md`

## 判定基準

| 判定 | 意味 |
|---|---|
| 実装 | 公開経路（CLI/ツール/serve/設定）から到達でき、テストで挙動が固定されている |
| 部分 | 部品はあるが本番経路から呼ばれない / 主要ケースが未対応 / テストが無い |
| 無し | コードが存在しない |
| 未確認 | 外部サービス・実機が必須で、この環境では検証できない |

## 実行したテスト

全スイートは回していない。GAP ごとの対象テストのみ実行し、すべて成功した。

| 対象 | コマンド（`-run` 抜粋） | 結果 |
|---|---|---|
| GAP-01/02/09/13 | `go test ./internal/tool -run 'TestLSPTool\|TestAutoFormat\|TestWaitChildren\|TestUpdatePlan'` | ok 4.572s |
| GAP-01 | `go test ./internal/lsp` | ok 0.946s |
| GAP-03 | `go test ./internal/hooks -run 'TestPreTool\|TestPostTool\|TestConfigPreCompact\|TestClaude'` | ok 3.351s |
| GAP-03 | `go test ./internal/agent -run 'TestPreCompactRunsBeforeAutomaticCompaction'` | ok（下段 agent と同時） |
| GAP-04/05 | `go test ./internal/mcp -run 'TestOAuth\|TestTokenStore\|TestRPCServer'` | ok 2.181s |
| GAP-06 | `go test ./internal/skill -run 'TestValidate\|TestDiscoverSkipsInvalid'` | ok 0.790s |
| GAP-07 | `go test ./internal/plugin -run 'TestDiscoverClaudeMarketPlugin'` | ok 0.989s |
| GAP-08/14/16/17 | `go test ./cmd/createcode -run 'TestCompactEndpoint\|TestCompactErrors\|TestRewindCmd\|TestRewindEndpoint\|TestMemoryCmd\|TestProjectRules\|TestRunJSONAutoContinueEvents\|TestAgentsListIncludesFile\|TestLoadAgentFilePrecedence\|TestMCPPublishResourcesAndPrompts\|TestSkillsEndpoint'` | ok 19.895s |
| GAP-09 | `go test ./internal/parallel -run 'TestChildrenWait'` | ok 0.942s |
| GAP-10 | `go test ./internal/approval`; `go test ./internal/provider -run 'TestChatRotates\|TestPingRotates\|TestChatDoesNotRotate'` | ok 0.905s / 1.637s |
| GAP-11/12/15 | `go test ./internal/agent -run 'TestAudit\|TestIdleAutoContinue\|TestCompactTokenBudget\|TestCompactBudgetAcceptsPercentage\|TestRunCompactsLongHistory'` | ok 1.734s |
| GAP-14/17 | `go test ./internal/session -run 'TestCompaction\|TestPlanAndApplyRewind\|TestApplyRewind'`; `go test ./internal/checkpoint` | ok 6.633s / 1.254s |
| GAP-16 | `go test ./internal/memory` | ok 1.275s |

## 判定表

| ID | 判定 | 到達経路（CLI or tool or API） | 根拠 `file:line` | テスト | メモ |
|---|---|---|---|---|---|
| GAP-01 LSP | 実装 | tool `lsp`（CLI `run`/`chat`、serve `/api/v1/prompt`、`/api/v1/tools` に表示） | `internal/tool/defaults.go:37`, `internal/core/registry.go:37`, `internal/tool/lsp.go:27`, `internal/lsp/client.go:213-254`, `cmd/createcode/main.go:870`, `cmd/createcode/serve.go:4981` | `internal/lsp/client_test.go:163`, `internal/tool/lsp_test.go:43` | `gopls` 未導入のため実サーバ E2E は未確認。tool 成功出力の単体テストは無い（fake server で client を検証）。 |
| GAP-02 自動整形 | 実装 | tool `write`/`edit`（run/chat/serve/schedule/parallel の agent 経路） | `internal/tool/fs.go:107`, `internal/tool/fs.go:167`, `internal/tool/format.go:30`, `internal/tool/format.go:147`, `internal/tool/format.go:211`, `internal/core/registry.go:37` | `internal/tool/format_test.go:26`, `internal/tool/format_test.go:149` | 対象は write/edit のみ。`replace`/`refactor`/`copy`/`move` と serve の直接書込 API は対象外。実 prettier は未検証。 |
| GAP-03 hooks | 部分 | `.createcode/hooks.json` + trusted plugin hooks（run/chat/serve/schedule） | `internal/hooks/hooks.go:49`, `internal/hooks/hooks.go:150`, `internal/hooks/hooks.go:188`, `internal/hooks/hooks.go:253`, `internal/hooks/hooks.go:266`, `cmd/createcode/main.go:910`, `cmd/createcode/serve.go:5043`, `internal/agent/agent.go:542`, `internal/agent/agent.go:565`, `internal/agent/agent.go:896` | `internal/hooks/hooks_test.go:17`, `internal/hooks/hooks_test.go:30`, `internal/hooks/hooks_test.go:93`, `internal/agent/precompact_test.go:11` | task/parallel の子エージェントは `Hooks` 未設定（`cmd/createcode/main.go:3084`, `cmd/createcode/main.go:5007`）で発火しない。agent 統合テストは `fakeHooks` で、実 Runner の E2E は無い。 |
| GAP-04 MCP OAuth | 部分 | MCP tool 呼び出し時の 401→refresh は到達。`Authorize`/DCR/PKCE と login CLI は本番経路なし | `internal/mcp/oauth.go:110`, `internal/mcp/oauth.go:239`, `internal/mcp/oauth.go:617`, `internal/mcp/oauth.go:660`, `internal/mcp/http.go:206`, `cmd/createcode/mcp.go:41`, `cmd/createcode/main.go:431` | `internal/mcp/oauth_test.go:264`, `internal/mcp/oauth_test.go:349`, `internal/mcp/oauth_test.go:409` | 非テストからの `mcp.Authorize` 呼び出しはゼロ。利用にはトークンが事前配置されている必要がある。parity の「実装済（PKCE/DCR/refresh）」は過大。 |
| GAP-05 MCP resources/prompts | 実装（サーバ面） | `POST /mcp` の `resources/list`/`resources/read`/`resources/templates/list`/`prompts/list`/`prompts/get` | `cmd/createcode/serve.go:387`, `cmd/createcode/serve_mcp_publish.go:23`, `internal/mcp/publish.go:217`, `internal/mcp/publish.go:223`, `internal/mcp/publish.go:268`, `internal/mcp/publish.go:274` | `internal/mcp/publish_test.go:127`, `cmd/createcode/serve_mcp_publish_test.go:58` | 外部 MCP クライアントからは利用可。自社エージェント側 client は tools のみ（`internal/mcp/mcp.go:546-549`）で、resources/prompts の消費経路は無い。subscribe/cursor/SSE は設計上未対応。 |
| GAP-06 skills 検証 | 部分 | tool `skill`、`GET /api/v1/skills`、MCP prompts | `internal/skill/validation.go:14`, `internal/skill/skill.go:42`, `internal/tool/skill.go:43`, `cmd/createcode/serve.go:2305` | `internal/skill/validation_test.go:8`, `internal/skill/validation_test.go:61` | 宣言済み `name`/`description` のみ検査。必須項目・YAML 構文・未知キーは未検査で、不正宣言は無言で skip。strict validation ではない。 |
| GAP-07 プラグイン | 無し | なし（market の enabled 状態を読むだけ） | `internal/plugin/enabled.go:33`, `cmd/createcode/serve.go:2598`, `cmd/createcode/main.go:361` | `internal/plugin/claude_test.go:607` | install/enable/remove/catalog は HEAD に存在しない。`unit/plugins` `7fbd7ac` のみ。§1.1 が証跡として挙げる doc も HEAD に無い。 |
| GAP-08 personas | 部分 | CLI `--agent` / `agents`、serve `/api/v1/agents` | `internal/agentdef/agentdef.go:20`, `cmd/createcode/main.go:591`, `cmd/createcode/main.go:406`, `cmd/createcode/serve.go:557` | `cmd/createcode/agentdef_test.go:71`, `cmd/createcode/serve_agents_test.go:142` | 親エージェントの persona のみ。`task` tool は `prompt` だけ（`internal/tool/task.go:22-26`）。subagent persona / reference / fork は `unit/personas` `0f8fdc2` のみ。 |
| GAP-09 wait_children | 部分 | tool `wait_children` | `internal/tool/defaults.go:39`, `internal/tool/wait_children.go:49`, `internal/parallel/children.go:89`, `cmd/createcode/main.go:3067-3078` | `internal/tool/wait_children_test.go:57`, `cmd/createcode/wiring_test.go:90` | `task` は同期（`internal/tool/task.go:36`）で、親が待つ時点で子は終了済み。`parallel` 子は `Children` 未登録。idle park ではなくツール呼び出し内のブロッキング。 |
| GAP-10 承認 / キーローテーション | 部分 | 承認: CLI run/chat、serve、schedule、approval API。キー: OpenAI 互換 Chat/Ping | `internal/approval/approval.go:13`, `internal/agent/agent.go:588`, `cmd/createcode/main.go:864`, `cmd/createcode/serve.go:5026`, `internal/provider/openai.go:103`, `internal/provider/openai.go:155`, `internal/provider/openai.go:192` | `internal/approval/policy_test.go:11`, `cmd/createcode/serve_approval_test.go:14`, `internal/provider/openai_test.go:66` | タスク表記は「承認」、parity 表記は「API キーローテーション」で番号が衝突。承認フレームワークは実装済みだが classify/bypass は未マージ（`unit/autoauth` `5a40767`）。`CREATECODE_API_KEYS` 単独は config で拒否（`internal/config/config.go:228`, `internal/config/config.go:304`）。stream/native provider は非対応。 |
| GAP-11 goal 監査 | 部分 | なし（`agent.Auditor` は未配線） | `internal/agent/audit.go:23`, `internal/agent/audit.go:36`, `internal/core/run.go:58`, `cmd/createcode/main.go:955` | `internal/agent/audit_test.go:47`, `internal/agent/audit_test.go:74` | 非テストからの呼び出しはゼロ。fail-closed な完了監査は `unit/audit` `87a33da` のみ。現行の完了判定は `--done` と max-turns。 |
| GAP-12 auto-continue | 部分 | CLI `run --auto-continue`、serve（env） | `cmd/createcode/main.go:700`, `cmd/createcode/main.go:755`, `cmd/createcode/main.go:916`, `internal/agent/agent.go:430`, `internal/agent/agent.go:435`, `cmd/createcode/serve.go:5053` | `internal/agent/auto_continue_test.go:15`, `internal/agent/auto_continue_test.go:64`, `cmd/createcode/auto_continue_test.go:20` | idle ナッジのみ。上限後ナッジは無い。limit 到達は成功終了。chat/parallel/subagent は未設定。 |
| GAP-13 plan 承認 | 無し | `update_plan` tool はあるが承認ゲート無し | `internal/tool/plan.go:27`, `internal/tool/plan.go:35`, `internal/core/registry.go:50`, `internal/agent/agent.go:588` | `internal/tool/plan_test.go:13` | `RequiresApproval() == false`。plan 承認用の API/CLI/route は無く、汎用 tool 承認だけ。 |
| GAP-14 手動コンパクト | 部分 | HTTP `POST /api/v1/sessions/{id}/compact` | `cmd/createcode/serve.go:485`, `cmd/createcode/serve.go:3163`, `internal/session/compact.go:16` | `cmd/createcode/compact_test.go:39`, `internal/session/compact_test.go:11` | CLI `compact` / chat `/compact` は無い（dispatch に無し）。CLI run/chat/schedule は `History` を使い compaction を無視（`cmd/createcode/main.go:852`, `:2926`, `:3299`）。 |
| GAP-15 compaction | 実装 | 全 agent run の自動 compaction（既定 0.75） | `internal/agent/compact_budget.go:10`, `internal/agent/agent.go:176`, `internal/agent/agent.go:333`, `internal/agent/agent.go:862-878` | `internal/agent/compact_budget_test.go:28` | token 予算は既定で有効。`SetCompactBudget` はテストのみ。`CREATECODE_COMPACT=0` は件数だけ無効化し token 予算は残る（`cmd/createcode/main.go:4462`, `:5605`）。 |
| GAP-16 メモリ階層 | 実装 | CLI `memory`、system prompt 注入（run/chat/schedule/parallel/serve） | `cmd/createcode/memory.go:14`, `internal/memory/hierarchy.go:49`, `internal/memory/hierarchy.go:229`, `internal/memory/hierarchy.go:266`, `internal/memory/hierarchy.go:281`, `internal/memory/hierarchy.go:311`, `cmd/createcode/main.go:4548` | `internal/memory/hierarchy_test.go:21`, `internal/memory/hierarchy_test.go:103`, `internal/memory/hierarchy_test.go:176`, `cmd/createcode/memory_test.go:62` | `/api/v1/memory` は legacy `memory.md` のみ（`cmd/createcode/serve.go:2512`）。memory 専用 tool は無い。UI 外。 |
| GAP-17 rewind | 部分 | CLI `rewind`、serve `POST /api/v1/sessions/{id}/rewind` | `cmd/createcode/main.go:190`, `cmd/createcode/serve.go:499`, `internal/rewind/rewind.go:37`, `internal/session/rewind.go:68`, `internal/checkpoint/checkpoint.go:93` | `cmd/createcode/rewind_test.go:16`, `cmd/createcode/serve_rewind_test.go:19`, `internal/session/rewind_test.go:13` | 会話は message seq 単位で実際に切れる。ファイル復元は pre-write checkpoint の時刻近似で、同一ターンに複数回書くと中間状態に戻る。schedule/parallel は checkpoint 無し。 |

## 報告と実装が違うもの

1. **GAP-07 は「実装済み」だが HEAD に実装が無い。** `docs/archive/createcode-feature-parity-2026-10-24.md:23` は install/enable/remove と local/HTTP catalog を実装済みとし `gap-07-plugin-market-2026-10-24.md` を証跡に挙げるが、doc もコード（`internal/plugin/market.go`, `cmd/createcode/plugin.go`）も HEAD に存在しない。実装は未マージの `unit/plugins` `7fbd7ac` のみ。HEAD にあるのは enabled 状態の読み取り（`internal/plugin/enabled.go:33`）だけ。
2. **GAP-08 は「実装済み」だが、subagent persona は無い。** `docs/archive/createcode-feature-parity-2026-10-24.md:24` は reference/fork まで実装済みとするが、HEAD の `task` tool は `prompt` のみ（`internal/tool/task.go:22-26`）。親エージェントの `--agent` は動くが、GAP-08 の本体は未マージの `unit/personas` `0f8fdc2`。
3. **GAP-11 は「fail-closed 実装済み」だが、本番経路が無い。** `docs/archive/createcode-feature-parity-2026-10-24.md:26` は実装済みとし doc を挙げるが、その doc は HEAD に無い。`internal/agent/audit.go` はテストからしか呼ばれず、完了を止めない。実装は未マージの `unit/audit` `87a33da`。
4. **GAP-04 は「PKCE/DCR/refresh 実装済み」だが、ユーザーがトークンを取得できない。** `docs/archive/createcode-feature-parity-2026-10-24.md:220` の記述に対し、`mcp.Authorize` の非テスト呼び出しはゼロで、`mcp login/logout/auth` も無い（`cmd/createcode/mcp.go:41` は list/trust/untrust/enable/disable のみ）。refresh は事前配置トークンがある場合だけ動く。
5. **GAP-06 は「strict 検証」ではない。** `docs/archive/createcode-feature-parity-2026-10-24.md:222` は実装済みとするが、`internal/skill/validation.go:14` は宣言済みフィールドだけを検査し、必須項目・YAML 構文・未知キーを見ない。不正は無言で skip され診断も無い。
6. **GAP-10 の番号が docs とタスクで衝突している。** タスクは「承認」、`docs/archive/createcode-feature-parity-2026-10-24.md:226` は「API キーローテーション」。承認フレームワークは動くが classify/bypass は `unit/autoauth` `5a40767` のみ。キーローテーションは `CREATECODE_API_KEYS` 単独では起動できず（`internal/config/config.go:228`, `:304`）、stream と native provider は回らない。parity の「実装済」は部分実装に対して過大。
7. **GAP-09 は「idle park」ではない。** `internal/tool/wait_children.go:49` はツール呼び出し内でブロックするだけで、run loop に park 状態は無い。`task` は同期（`internal/tool/task.go:36`）なので、親が `wait_children` を呼べる時点で子は終了済み。`gap-09-wait-children-2026-10-24.md:53` は「本番配線が無い」としているが、配線自体は `cmd/createcode/main.go:3067-3078` で済んでいる（doc が stale）。
8. **GAP-13 は「UI 待ち」ではなく backend も無い。** `docs/autonomy/units/final-verification-2026-10-25.md:94` は GUI 待ちと読めるが、plan 承認用の API/route/CLI は存在しない（`internal/tool/plan.go:35` は `RequiresApproval=false`）。`docs/archive/createcode-feature-parity-2026-10-24.md:53` の「GAP-13/14 の UI 面」だけという整理も過大。
9. **GAP-14 は route がある。** `docs/archive/createcode-feature-parity-2026-10-24.md:86` は「手動 `/compact` のルート/コマンド無し」とするが、`cmd/createcode/serve.go:485` に HTTP route がある。CLI/UI と CLI run 系への反映が無いのが正しい。
10. **GAP-15 は件数ベースではない。** `docs/archive/createcode-feature-parity-2026-10-24.md:231` は `◐（件数ベース）` のまま。実際は token 予算 0.75 が既定で有効（`internal/agent/agent.go:176`, `:862-878`）。ただし `CREATECODE_COMPACT=0` の説明（`cmd/createcode/main.go:5605`）は token 予算を止めないため誤解を生む。
11. **GAP-03 は docs の記述とコードが逆。** `docs/archive/createcode-feature-parity-2026-10-24.md:79` は PreToolUse/PostToolUse/PreCompact 非対応・Notification 等のみ対応とするが、コードは Pre/Post/PreCompact を実装し、その他を警告に落とす（`internal/hooks/hooks.go:150-159`）。また task/parallel 子では hooks が動かない。
12. **GAP-17 は「実装済み」だけでは足りない。** parity-loop 台帳は実装済みとして列挙するが、ファイル復元は message 単位ではなく checkpoint 時刻近似で、同一ターン内の複数書込を正しく戻せない（`internal/checkpoint/checkpoint.go:93`, `internal/session/rewind.go:68`）。
13. **§2 の古い行が残っている。** GAP-01/02 は §1.1 で実装済みだが §2 は「無し/部分」のまま（`docs/archive/createcode-feature-parity-2026-10-24.md:66-67`）。GAP-16 も §2 は `◐`（`:232`）だが §1.1 は実装済み。

## 未確認の理由

- **GAP-01（実 LSP）**: この環境に `gopls` が無い（`Get-Command gopls` 不成立）。テストは fake LSP server と unavailable 経路のみで、実 `gopls` の定義/参照/診断 E2E は未確認。
- **GAP-02（prettier）**: `prettier` が PATH にも `node_modules/.bin` にも無い。Go/JSON は実装・検証済みだが、JS/TS/CSS の実整形は未確認（テストは「ローカル未導入なら skip」を固定）。
- **GAP-04（外部 OAuth/DCR）**: 外部認可サーバが無いため、実 DCR/PKCE/refresh は未確認。`httptest` の fake discovery/token endpoint で挙動のみ固定している。そもそも本番起動経路が無い。
- **GAP-05（外部 MCP クライアント）**: 第三者 MCP クライアント実機は使っていない。`httptest` で `/mcp` の JSON-RPC を直接叩いて検証した。
- **UI 面（GAP-13/14 など）**: `desktop/**` は本監査の対象外。サーバ/CLI の到達性のみ判定した。
- 上記以外の GAP はローカルで到達性とテストを確認できたため「未確認」判定は無い。

## 次に直すべき上位3件（重大度順）

1. **GAP-11: fail-closed な goal 監査を本番経路へ配線する（または `unit/audit` をマージする）。**
   現状は `internal/agent/audit.go` が死んでおり、`--done` の成否だけで完了扱いになる（`internal/core/run.go:58`, `cmd/createcode/main.go:955`）。「独立監査が失敗したら完了しない」という契約が製品に入っていない。serve/parallel も `--done` 経路のままなので、監査を入れるなら 3 経路すべてに適用するか、明示的に scope 外と宣言する必要がある。
2. **GAP-07/08/11 の「master 統合済み」報告を是正する。**
   §1.1 と parity-loop 台帳は 3 件を実装済みとして列挙するが、実体は未マージの `unit/plugins` `7fbd7ac`、`unit/personas` `0f8fdc2`、`unit/audit` `87a33da`。証跡 doc も HEAD に無い。リリース判定をこの台帳で行うと、secfix と同種の「報告と実装のズレ」を再発する。まず台帳を「未マージ」に直し、次に統合する。
3. **GAP-03: 子エージェントにも hooks を適用する。**
   `task`/`parallel` の子は `core.NewAgent` に `Hooks` を渡しておらず（`cmd/createcode/main.go:3084`, `:5007`）、PreToolUse による拒否や PreCompact が子で効かない。ポリシー回避経路になるため、承認ポリシーと同様に子へ伝播させる。あわせて GAP-09 の `wait_children` を非同期子/parallel run に接続する（現状は同期 `task` と噛み合わず実質未使用）。

補足（次点）: GAP-04 の `mcp login` 導線（Authorize の本番呼び出し）と、GAP-10 の `allow-always` が raw JSON を `allow_cmd` に書く不整合（`cmd/createcode/serve.go:4483-4489`, `internal/approval/async.go:36`）。

## 判定内訳

| 判定 | 件数 | GAP |
|---|---|---|
| 実装 | 5 | GAP-01, 02, 05, 15, 16 |
| 部分 | 10 | GAP-03, 04, 06, 08, 09, 10, 11, 12, 14, 17 |
| 無し | 2 | GAP-07, 13 |
| 未確認 | 0 | —（個別の E2E 未確認理由は上記） |
| 合計 | 17 | |

## 制約の遵守

- 変更は本 doc のみ（`.go` 変更なし）。
- 外部ネットワーク・GUI は使用していない。
- テストは対象 `-run` のみ。全体 15 分以内、1 テスト 60 秒以内。
- push はしていない。
