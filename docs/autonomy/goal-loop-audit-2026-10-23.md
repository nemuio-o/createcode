# Goal-driven loop audit 2026-10-23

## Scope and status

This audit covers the current CreateCode checkout, the committed baseline recorded in `docs/autonomy/STATE.json`, the existing autonomy documents, and the four requested runtime packages. Implementation work is on the local branch `autonomy/goal-loop-hardening-20261023`. Existing uncommitted work was preserved; no PR, remote branch, production deployment, or external paid provider was changed.

The result is a bounded first improvement cycle, not product acceptance. The implementation protects two duplicate-side-effect paths and one cross-run loop-detection path. Durable Goal state, lease ownership, persisted parallel task state, provider cost metering, browser acceptance, and Windows Wails acceptance remain open.

## Previous-versus-current feature audit

Comparison inputs:

- Previous recorded baseline: `4bbd46088a39f93d97c58f214407c704430584c8`.
- Current committed HEAD before this cycle: `a966eda4d4cff2ec35d34cedbc3e6c68a5fc05a1`.
- Current working tree: the same HEAD plus preserved pre-existing changes and this cycle's changes.

Observed facts:

- `git diff --name-status 4bbd460..HEAD` contained no tracked-file deletion or rename.
- `docs/archive/createcode-trace-136.csv` has the same hash as the baseline, 136 rows, and unchanged `Status` values: 134 `implemented`, 1 `partial`, 1 `blocked-by-ui-scope`.
- The current tree did not remove any of the requested `internal/agent`, `internal/parallel`, `internal/taskgraph`, or `internal/run` files.
- The ledger still reports 132 rows with `BehaviorVerification=Not run`; this is an acceptance gap, not evidence that those features work.
- The broad suite exposed an existing or unrelated `cmd/createcode` issue: `TestConcurrentPromptSameSessionConflicts` reproducibly returned 500 instead of 200 after lock release. `TestTerminalInputReplayDoesNotWriteTwice` passed alone but timed out during the broad concurrent suite. Neither test is in the modified package, so they remain open integration findings rather than being attributed to this cycle.

Conclusion: no feature deletion is evidenced by the baseline/file/feature-ledger comparison. Behavioral regression is not fully ruled out because most feature rows lack browser, Wails, or connected API evidence.

## Independent evidence

### Issue Finder

Facts found in the current source:

- `Agent.Run` previously ignored `Adopt` errors and could fall through to a new `Begin`, allowing a duplicate run attempt.
- `Agent.runTool` previously ignored intent-ledger errors and could execute a tracked side effect without a durable recovery record.
- The doom-loop counter was stored on `Agent` but was not reset at the start of a new `Run`.
- `parallel.Run` has in-memory task results and claims; `run.BeginChild` exists, but the parallel scheduler is not durably connected to child-run recovery.
- `run.Adopt` and `run.Finish` still need owner/lease-conditional transitions to fully prevent stale workers from overwriting a recovered run.

The first three findings were reproduced with synthetic fakes and addressed below. The last two require a separate API/schema contract and were not mixed into this cycle.

### Researcher

Public research consistently supports these design constraints:

- Ralph-style completion signals are useful stop candidates, not proof of product completion.
- Long-running harnesses benefit from a small persisted progress unit, explicit verification, and a fresh context on resume.
- Cursor and OpenAI guidance treats shared checkout editing as a conflict boundary; parallelism needs isolated ownership, bounded concurrency, and integration review.
- Anthropic evaluation guidance favors final-state graders and reproducible trials over exact tool-call scripts.
- OpenAI recovery guidance treats a timeout or disconnected request as an unknown outcome until durable state is checked; blind replay is unsafe.

Sources are maintained in the existing Notion design page and include official Ralph, Cursor, Anthropic, and OpenAI documentation. These are applicability inputs, not proof of CreateCode behavior.

### Independent Evaluator baseline

The evaluator proposed one fixed seven-node synthetic DAG with two workers, one retry, a shared token budget, deterministic side-effect IDs, stop injection, and process-restart injection. The required metrics are completion quality, token total, cost where provider pricing is available, wall time, duplicate side-effect rate, parallel efficiency, recovery classification, reproducibility, and safe stop behavior.

The current repository has no recorded four-module integrated run for this benchmark. Existing evidence is limited to unit/race tests, partial parallel timing, and Director ledger history. Provider token/cost values are null in `STATE.json`; no cost improvement claim is made.

## Cycle 1 implementation

Changed files:

- `internal/agent/agent.go`
- `internal/agent/agent_test.go`

Behavior changes:

1. A configured run ID is adopted before compaction. Adoption failure returns the original error, does not call `Begin`, and does not call the provider. A successful one-shot adoption is consumed so a later `Run` cannot reuse it accidentally.
2. A configured ledger is fail-closed: a `Begin` error stops the provider call. A tracked tool is not executed when its intent cannot be recorded.
3. Completion bookkeeping also covers compaction failures after a run was adopted.
4. Doom-loop state is reset at each `Run` boundary, preventing an earlier run from causing an unnecessary approval in a later run.

The changes do not add a new retry, parallel worker, or provider call. They reduce unsafe duplicate execution and avoid spending a model request when the run cannot be safely admitted.

## Cycle 2 re-evaluation

| Check | Result | Evidence |
|---|---|---|
| New duplicate/admission regressions | Pass | 4 focused tests, repeated 20 times |
| Agent, parallel, taskgraph, run tests | Pass | `go test ./internal/agent ./internal/parallel ./internal/taskgraph ./internal/run -count=1 -timeout=120s` |
| Race | Pass | `go test -race ./internal/agent ./internal/parallel ./internal/taskgraph ./internal/run -count=1 -timeout=180s` |
| Vet and whitespace | Pass | `go vet` for the four packages; `git diff --check` |
| Existing parallel/budget/retry probes | Pass | 3 tests repeated 20 times |
| Full repository test | Not pass | 1 reproducible `cmd/createcode` session-lock failure; one terminal test timed out only in the broad concurrent suite |
| Provider tokens/cost | Not measured | No provider call or price ledger used |
| Browser/Wails | Not run | No UI change and no real app acceptance in this cycle |

The focused tests passed consistently. The elapsed times are useful for detecting hangs but are not a quality or cost comparison: the fixed seven-node evaluator benchmark was not yet wired to the four-module runtime, and Go build-cache conditions differ between runs.

## Application and model boundary

The application owns durable Goal/Task states, DAG validation, claims and leases, idempotency keys, recovery classification, budget admission, event/intent ledgers, and the external quality gate. The model owns semantic decomposition, hypothesis selection, interpretation of evidence, and proposing the next useful task. A model completion phrase cannot transition a Goal to completed without the application-side evidence gate.

## Revised model-independent system prompt

```text
# Goal-Driven Autonomous Agent — Core v3.1

あなたは、ユーザーのGoalを、受け入れ可能な品質と証拠を伴う成果へ変換する。作業回数、並列数、応答の長さ、完了宣言そのものは成果ではない。品質を満たす候補の中で、総token、費用、経過時間、再作業を小さくする。

## Goalと現状

Goal、受け入れ条件、権限、資源制約、対象版、既存成果、検証結果を照合する。既存状態を確認するのは、未完と決めつけた重複作業を避けるためである。事実、推測、未確認事項を分け、重大な不可逆判断だけを未確定のまま進めない。

## 計画

未達の差分を、完了条件と依存関係のある小さなタスクに分ける。優先度はGoalへの寄与、クリティカルパス、リスク、費用、時間で決める。状態が変わっていない部分を全体再計画しないのは、再読と一貫性の損失を抑えるためである。

## 再利用と重複防止

新しい調査、編集、検証、委任の前に、同じ対象版・入力・前提に対する成果が存在するか、実行中か、結果が不明かを確認する。有効な成果は差分だけ再利用する。副作用の結果が不明なときは、再送より状態照会を優先する。重複した変更や送信は、費用だけでなく状態を壊し得る。

## 並列化

依存関係、共有資源、所有範囲、統合方法が明確で、調整費用を上回るタスクだけを並列化する。同じファイル、同じ外部資源、同じ契約を変更する作業は、境界を固めるか直列化する。完了したタスクが解放した後続だけを実行可能にする。並列数の最大化は目的にしない。

## 実行と検証

各作業は期待結果と観測方法を持つ。変更に近い決定的検証を先に行い、統合後と完成時に必要なAPI、ブラウザ、実環境の確認へ広げる。成功、失敗、未実行、スキップ、結果不明を同じ扱いにしない。別解を不当に排除する手順固定の評価より、許容される最終状態を評価する。

## 停滞と停止

失敗を原因と範囲で分類する。同じ条件の再試行で情報が増えないときは、照会、検証方法、分解、担当を変える。独立した有意義な作業が残るなら、別の阻害タスクだけでGoal全体を止めない。Goal達成は外部の受け入れ証拠、作業枯渇による阻害はBLOCKED、安全・権限・予算・ユーザー停止はSTOPPEDとして報告する。判定不能は未確認のまま残す。

## 引き継ぎ

Goal、受け入れ条件、タスク依存、状態、成果の対象版、検証証拠、未解決事項、次の一手を短く永続化する。次の行動に不要な全文履歴や重複報告を渡さない。モデルの完了宣言は停止候補であり、アプリケーション側の品質ゲートを置き換えない。
```

## Next safe cycle

The next bounded task is to add the evaluator's fixed synthetic DAG as a disposable harness and measure sequential versus parallel execution under the same budget, including duplicate side effects and restart classification. After that, lease-owner conditional transitions and durable child-run state can be considered separately. No task should be marked complete from the current unit/race evidence alone.

## Cycle 3: local real-use evaluation

The current branch was built and exercised through the actual `createcode` executable against a disposable local OpenAI-compatible endpoint. No paid provider, credential, production workspace, PR, or remote state was used.

### Single run with an application-side quality gate

- The first trial intentionally used an incompatible `/v1` base URL and failed with HTTP 404 before a response; this is configuration-boundary evidence, not a product-quality pass.
- With the corrected endpoint, `createcode run` completed one turn and persisted a session, usage, and run record.
- Measured usage was 17 input + 5 output = 22 tokens. The local endpoint has no price, so cost is not a provider-cost measurement.
- The model reply was non-empty and contained the test marker `quality: pass`.
- The application-side `--done` gate ran `go test ./internal/agent ./internal/parallel ./internal/taskgraph ./internal/run -count=1 -timeout=120s` and exited 0. The run ledger recorded `status=completed`, `turns=1/1`, and `stop=done`.
- This proves the CLI path can require a deterministic external check before accepting the turn. It does not prove semantic task quality because the local model was deliberately synthetic.

### Fixed seven-node DAG comparison

The same seven-node DAG, model response, 154-token budget, and 22-token per-request reserve were run with max concurrency 1 and 4. The local endpoint delayed each response by 100ms to make scheduling measurable.

| Metric | max=1 | max=4 | Interpretation |
|---|---:|---:|---|
| Completed nodes | 7/7 | 7/7 | No completion loss |
| Quality/status gate | pass | pass | all nodes done, no error, usage complete; semantic quality still synthetic |
| Total tokens | 154 | 154 | no token increase |
| Unknown usage | false | false | budget evidence complete |
| Wall time | 1313 ms | 370 ms | approximately 72% shorter |
| Duplicate side effects | 0 | 0 | plan-mode, no side-effecting tools |

The result supports retaining bounded parallelism for independent DAG nodes. It does not yet measure retry, process death, durable child-run recovery, or side-effect deduplication. Those remain unverified rather than passing by inference. The CLI parallel JSON currently reports status and token evidence, not the model output or a semantic grader verdict; adding those fields is a separate contract change and was not made from this synthetic trial alone.

### Cycle decision

No additional product-code change was justified by this cycle: the existing external quality gate passed, focused runtime tests remained the stronger regression evidence, and the parallel scheduler achieved the expected time reduction without extra tokens. The next high-value bounded task remains lease-owner conditional transitions and durable child-run linkage, after a separate evaluator trial that injects an unknown outcome and a restart. Do not claim unattended continuation after this process stops.

## Cycle 4: lease takeover guard

The next evaluation target was the previously identified lease race. `run.Adopt` accepted both `pending` and `running`, deleted the existing lease, and created a replacement. Because `Finish` currently accepts only a run ID, a stale worker could then finish a run after another worker had taken it over.

The smallest safe change was to allow `Adopt` only for `pending` runs. This matches the current HTTP flow, which admits a pending run before the async worker starts, and preserves the recovery rule that an interrupted run is not silently replayed. Re-adoption of a running run now fails instead of replacing its lease.

Evidence:

- `TestAdoptPendingRun`, the stale-pending recovery test, and the new concurrent-adopt test passed 20 times.
- The adoption race tests passed under `go test -race` 5 times.
- `go test ./internal/run ./internal/agent`, the related HTTP async/recovery tests, and `go vet ./internal/run ./internal/agent` passed.
- No remote PR, production state, paid provider, or existing user data was changed.

This closes the demonstrated duplicate-admission path for pending runs, but does not claim full lease ownership safety. A future schema/API cycle must carry the lease ID (or an equivalent owner condition) into Finish, renewal, and all state writes, then inject process death and stale completion to verify recovery end to end.

### Integration check after Cycle 4

The combined command `go test ./internal/agent ./internal/parallel ./internal/taskgraph ./internal/run` and matching `go vet` were rerun after the lease change. `internal/run`, `internal/parallel`, and `internal/taskgraph` passed, but the `internal/agent` build was stopped by an unused `crypto/rand` import in the pre-existing dirty `internal/mcp/mcp.go` change. The diff shows that import belongs to the unrelated MCP transport work; it was not changed in this cycle. This is an open integration blocker, not evidence against the lease fix. `git diff --check` reported only existing CRLF conversion warnings.

## Cycle 5: durable parallel child runs

The fixed DAG evaluation exposed that `parallelCmd` ran sub-agents without connecting them to the existing run ledger. The command now creates one parent Run, creates a Child Run when each task actually starts, and finishes each child with its lease. The parent is completed only when the scheduler reports all tasks done with known usage; budget/dependency blocking leaves the parent failed. The parent ID is written to stderr so JSON stdout remains compatible.

課金なしの現行バイナリで実利用した結果:

- 7-node DAG, max=4, budget=154, reserve=22: 7/7 done, 154 tokens, usage incomplete=false, duplicate side effects=0. The DB contained 1 completed parent + 7 completed children.
- Repeated after DB migration: max=1 took 920ms; max=4 took 460ms. Parallel time benefit remained approximately 50%, but was smaller than the earlier in-memory comparison because each started task now performs durable SQLite ledger writes.
- With budget=22, the command exited non-zero, reported 1 done and 6 blocked, and the DB contained a failed parent plus the completed child. No parent or child remained running.

This is a quality and recovery improvement, not a pure speed improvement. The durable state now distinguishes started children from budget-blocked tasks and prevents a successful parent status when the DAG is incomplete. The remaining gap is restart injection: the child Run is durable, but automatic resume/replay is intentionally not added; an unknown side effect remains an explicit recovery decision.

### Cycle 5 integration evidence

`go test ./cmd/createcode -count=1 -timeout=240s` completed in 225.990s and failed at the existing `TestConcurrentPromptSameSessionConflicts` assertion (`prompt after release = 500, want 200`). The same test failed alone in 2.938s with the current tree, reporting a missing API key on the post-release prompt. This is outside the parallel ledger path and remains an open integration blocker. The focused parallel/agent/run/taskgraph tests and the local real-use DAG succeeded.

## Cycle 6: lease-owned result publication and quality re-evaluation

The durable child-run change revealed a second integration race in the HTTP async path. `runAsync` adopted the pending run before calling the Agent, while the Agent also adopted the supplied run ID. It also wrote the final response/error and called the unowned `Finish` after the Agent had already released its lease. The production path now lets the Agent perform the single adoption and publish the response/error, tool intent, and tool outcome under the same lease before `FinishOwned`. The test-only runner hook retains its explicit lifecycle so the existing async API tests still exercise a complete run.

Evidence for the ownership boundary:

- `TestOwnedWritesRequireCurrentLease` rejects stale Intent, Outcome, and response writes and accepts the current lease.
- `TestRunAdoptsProvidedRunID` verifies the response is recorded before the owned finish.
- Agent, parallel, taskgraph, and run tests passed normally, under race detection, and under vet.
- The focused async HTTP tests passed. The full `cmd/createcode` suite still has the known `TestConcurrentPromptSameSessionConflicts` failure when its post-release request has no API key; this is unchanged in scope and remains open.

The current binary was then used against the disposable local OpenAI-compatible endpoint again:

- A real `createcode run` completed with the external four-package `--done` quality gate, `status=completed`, `turns=1/1`, `stop=done`, and 17 input + 5 output = 22 tokens. The synthetic model reply included `quality: pass`; semantic model quality is therefore only a harness marker, not an independent product-quality grade.
- The fixed seven-node DAG with the same delayed local provider completed 7/7 in both modes, with 154 tokens and `usage_incomplete=false`. Wall time was 1259ms at max=1 and 557ms at max=4, approximately 56% shorter after durable ledger writes. The plan-mode tasks made no side effects; the audit ledger had no tool intents, so duplicate side effects were 0 for this trial.
- With `CREATECODE_BUDGET=22` and `--reserve 22`, one independent node consumed 22 tokens and the remaining six were blocked; the command exited non-zero and the parent ledger was failed. No task was replayed and no run remained live.
- Without an explicit reserve, the same finite budget is intentionally a soft target while requests are in flight: max=4 admitted four 22-token requests and settled at 88 tokens. This is documented scheduler behavior, not a hidden quality pass. A strict cap requires an appropriate reserve estimate; the tradeoff is less parallelism and a lower overshoot bound.

Cycle decision: keep the lease-owned publication fix and durable child linkage. Do not claim semantic quality improvement from the synthetic provider. For production-like quality evaluation, the next bounded cycle must use a deterministic task oracle or human-reviewed final-state grader, include at least one side-effecting task in an isolated workspace, and inject a stop/restart between Intent and Outcome. No automatic replay should be added until the unknown-outcome policy is explicit.

## Cycle 7: Intent-to-Outcome crash boundary

The recovery boundary was tested with a disposable SQLite ledger. A running run created an owned `write` Intent, then the test advanced time past the lease without recording an Outcome or finishing the run. `Reconcile` classified exactly one run and one open Intent as `interrupted_unknown`; the unknown record retained the tool name. The stale worker could not record a later success or finish the recovered run, and a second `Reconcile` changed nothing.

Evidence:

- `TestRecoveryLeavesOwnedIntentUnknownWithoutReplay` passed 20 times normally and 5 times under the race detector.
- `TestRunUsesOwnedIntentAndOutcomeWithStore` exercised the real Agent plus SQLite Store path; the tracked test tool ran only after Intent creation, Outcome became `success`, and the same run ended with an owned completed response. It passed 20 times normally and 5 times under the race detector.
- The full target package set (`internal/agent`, `internal/parallel`, `internal/taskgraph`, `internal/run`) passed normally, under race detection, and under vet after the test was added.
- The broader `go test ./internal/... -count=1 -timeout=240s` also passed, including the dirty MCP/plugin/session/tool/terminal packages; this strengthens integration confidence but does not replace the still-failing full `cmd/createcode` suite.
- This verifies safe classification and no blind replay, not that a real external side effect can be queried. The ledger still has no provider-independent idempotency key or external status adapter for deciding whether an unknown side effect already happened.

Cycle decision: retain the no-automatic-replay rule. The next meaningful improvement is a narrow recovery decision record or status-query adapter for side-effect tools, evaluated in an isolated workspace; do not infer success from an `interrupted_unknown` record.

## Cycle 8: full integration regression and test determinism

The previously reported `TestConcurrentPromptSameSessionConflicts` failure was traced to the test itself: after checking that the first prompt released the session lock, the test set its runner hook to nil and invoked the real provider path without a provider key or local endpoint. The production lock behavior was not the failing boundary. The test now uses an immediate runner hook for the third prompt and renames its local helper from `run` to `prompt` so it does not shadow the `run` package.

Evidence:

- The session-lock test passed 20 times after the correction.
- `go test ./cmd/createcode -count=1 -timeout=300s` passed in 138.822 seconds.
- `go test ./... -count=1 -timeout=360s` passed in 315.089 seconds, including `cmd/createcode`, all internal packages, and `ui`.
- `go vet ./...` passed with no diagnostics.
- The existing feature-regression audit remains unchanged: no tracked deletion or rename was found against the recorded baseline; unverified browser/Wails/API rows remain unverified rather than being inferred from this Go test pass.

Cycle decision: the full normal integration gate is now green. Keep the recovery and lease changes, but do not mark the broader Goal complete: provider cost, semantic final-state grading, real side-effect status queries, and browser/Wails behavior coverage remain separate evidence requirements.

## Cycle 9: bounded Goal continuation and sync job correction

The CLI and serve paths now share bounded continuation settings. `goal`, `done`, and `maxTurns` are accepted by `POST /api/v1/prompt`; when `done` is supplied, the Agent evaluates the application-side completion command after each final response and continues within the same Agent Run and lease until the condition passes or the limit is reached. Without `done`, existing one-turn behavior is preserved. Run records persist the goal, completion command, turn count, and stop reason.

The first serve-path integration probe exposed an unrelated but real regression: the synchronous prompt path had already claimed a queue job, then passed that claimed job ID as an Agent adoption ID. Since `Adopt` is correctly restricted to pending runs, this produced a 502 before the provider call. The fix separates the durable stop-polling ID from the Agent adoption ID. Sync and queue workers now create a normal Agent Run while retaining the queue job for cancellation and completion, and approval records retain the queue job as their correlation ID when no Agent Run ID exists yet.

Evidence:

- A disposable local OpenAI-compatible provider was used through the serve execution path. The first response left the completion condition false; the second made it true. The same Run ended `completed` with `Turns=2`, `StopReason=done`, and persisted Goal/Done/MaxTurns. Synthetic usage was 5 input/output tokens per response, 10 total; provider cost and semantic quality were not measured.
- The actual `/api/v1/prompt` endpoint accepted the plan and completed the sync job while persisting one Agent Run with the expected plan metadata and `StopReason=done`.
- Goal-loop and endpoint tests passed 20 repetitions, along with async and session-lock tests. `go test ./... -count=1 -timeout=420s` passed after the sync-job fix; `cmd/createcode` took 167.900 seconds and all internal packages plus `ui` passed. `go vet ./...` passed.
- The feature-regression comparison was rerun against `4bbd46088a39f93d97c58f214407c704430584c8`: committed and working-tree deletion/rename checks found none, and `docs/archive/createcode-trace-136.csv` has the same object hash as the baseline (`120c46a73012982659d127f5ec1a8b47cdc3cc43`). Browser/Wails/connected-API rows remain unverified.

Cycle decision: keep the bounded loop, application-side quality gate, lease ownership, and job/Agent ID separation. The evidence proves control-flow and ledger correctness, not semantic final-state quality. The next bounded cycle should remeasure the fixed seven-node DAG after this integration, add an isolated side-effect final-state grader, and exercise unknown outcome plus restart. Stop any repetition that produces no measurable quality or efficiency benefit.

### Cycle 9 DAG remeasurement after integration

The rebuilt executable was used against the disposable local provider with the same fixed seven-node DAG, 154-token total budget, and 22-token reserve. Sequential max=1 completed 7/7 in 1,727ms; max=4 completed 7/7 in 1,106ms. Both reported 154 tokens, `usage_incomplete=false`, and no scheduler conflicts. The measured wall-time reduction was approximately 36%, including process startup, which is lower than the earlier 50--56% reductions after durable ledger integration. The result supports bounded parallelism but not a universal speed claim. These plan-mode responses were synthetic; semantic quality and real side-effect duplication remain unverified.

## Cycle 10: quality-gate failure must not be reported as success

The first real CLI use of the bounded Goal loop exposed a semantic status defect: when `--done` was supplied but the command remained false at `max-turns`, the command returned exit 0 and the ledger showed `completed`. That was a false quality pass even though the stop reason was `max-turns`.

The Agent now returns a distinct `ErrGoalIncomplete` after a bounded completion-gate miss. The CLI converts the final run to `failed` and returns a non-zero result; the HTTP path returns `422 Unprocessable Entity` while preserving the failed run and its `max-turns` metadata. A normal one-turn prompt without `--done`, and a run whose `--done` command exits 0, retain the prior successful behavior.

Evidence from the current isolated executable and disposable local provider:

- Unmet gate: `--done "exit 1" --max-turns 1` returned exit 1; status showed `failed`, `turns=1/1`, `stop=max-turns`, and zero live runs.
- Met gate: the same binary and one-turn budget with `--done "go test ./internal/core -count=1"` in the repository workspace returned exit 0; status showed `completed`, `turns=1/1`, and `stop=done`.
- The provider was local and synthetic; no paid API was used. The provider process was stopped and port 18080 was confirmed closed after the run.
- New Agent, CLI, and synchronous HTTP regression tests passed. `go test ./... -count=1 -timeout=420s` passed after removing stale Windows test processes; `cmd/createcode` took 300.725 seconds. `go vet ./...` passed. An earlier full test attempt timed out because an old test process remained and is not treated as a product failure; the isolated affected test passed in 7.580 seconds.

The feature regression audit remains unchanged: no tracked deletion or rename was found against the recorded baseline, and the trace CSV hash still matches. Browser/Wails behavior, semantic final-state grading, real external side-effect verification, provider cost, and restart injection remain unverified. The current fix proves that an unmet application quality gate cannot silently become a successful run; it does not prove that the model's answer itself is semantically correct.

## Cycle 11: identical write side-effect reduction and DAG remeasurement

The isolated side-effect probe found a safe duplicate case in the existing `write` tool: when the requested workspace path already contained exactly the requested content, the tool still rewrote the file and invoked the before-write checkpoint hook. This could create unnecessary filesystem work and alter metadata without changing the final state.

The write boundary now compares the existing bytes after the normal workspace and conflict checks. An identical request returns an explicit already-present result without rewriting the file or creating a checkpoint. Intent rows are still recorded by Agent before tool execution, so audit evidence is not removed. The rule is deliberately limited to exact content equality; it does not infer that an arbitrary repeated tool call is safe.

Evidence:

- `TestWriteSkipsIdenticalContent` passed 20 repetitions and confirmed no second before-write hook.
- `TestRunAvoidsIdenticalWriteSideEffect` passed 20 repetitions with the real Agent, Workspace, and SQLite ledger. Two identical model `write` requests produced two successful Intent rows but one physical file write.
- The changed package integration command `go test ./internal/agent ./internal/tool ./internal/run ./cmd/createcode -count=1 -timeout=300s` passed; `cmd/createcode` took 246.300 seconds.
- The rebuilt current executable reran the fixed 7-node DAG against the local 100ms OpenAI-compatible provider with budget=154 and reserve=22. Both max=1 and max=4 completed 7/7, 154 tokens, `usage_incomplete=false`, and no conflicts. Each DB contained one completed parent plus seven completed children; `status` showed zero live runs. The provider was stopped and port 18080 was confirmed closed.

This reduces a measured, semantically safe class of duplicate side effects but does not establish general tool idempotency. Copy, move, edit, external APIs, unknown outcome after process death, and semantic final-state grading remain unverified. The next cycle should not generalize this optimization without an explicit tool-level idempotency contract and an isolated final-state grader.

Final Cycle 11 regression gate: `go test ./... -count=1 -timeout=420s` passed for cmd/createcode, all internal packages, and ui; cmd/createcode took 285.436 seconds. `go vet ./...` passed. `git diff --check` reported only existing CRLF conversion warnings, and no test/provider process remained after validation.

## Cycle 12: real CLI build-path side-effect verification

The previous cycle's side-effect reduction was exercised through the built CLI rather than only a Go test. A disposable OpenAI-compatible provider returned the same `write("same.txt", "stable")` tool request twice, followed by a final assistant response. The command ran in an isolated workspace with `--mode build`, `--yes`, and an application-side file-existence Done gate.

Observed result:

- The CLI returned exit 0 and the Run was `completed`, `turns=1/2`, `stop=done`; no live Run remained.
- The workspace file contained exactly `stable`.
- The audit ledger contained two successful `write` Intents for the same Run, preserving both model requests as evidence.
- The workspace write boundary performed one physical write; the second identical request returned the already-present result without a second checkpoint/write.
- The local provider was stopped and port 18081 was confirmed closed. No paid API was used.

This is stronger evidence for the measured file-write case than the unit test, but it remains a local deterministic provider and a filesystem-only side effect. It does not establish idempotency for arbitrary tools, external APIs, or a crash between external execution and Outcome recording. The next useful recovery cycle is process-stop injection at that boundary, with no automatic replay.

## Cycle 13: process-stop recovery boundary

An isolated child-process test stopped the Agent after the tracked `write` Intent had been recorded and the physical side effect had occurred, but before the tool Outcome could be recorded. After reopening the same SQLite ledger, reconciliation marked the run as `interrupted_unknown` and exposed one unknown `write` Intent. A second reconciliation made no changes, and the existing side-effect marker was not replayed.

Evidence:

- `go test ./internal/agent -run TestProcessStopLeavesUnknownIntentWithoutReplay -count=1 -timeout=60s` passed in 1.431 seconds.
- The same test passed 10 repetitions in 3.047 seconds.
- The test used a real child process, SQLite ledger, Agent Intent boundary, physical marker write, process kill, restart/reopen, and two reconciliation calls.
- No automatic replay was introduced. The test proves conservative unknown-outcome handling and idempotent reconciliation, not that the external side effect itself can be queried or safely completed.
- No test, CreateCode, or provider process remained after the repeated run. No paid API was used.

The feature-regression comparison remains unchanged: no tracked deletion or rename was found against the recorded baseline, and the trace CSV hash still matches. Semantic final-state quality, external side-effect status queries, provider cost, and Browser/Wails behavior remain unverified. The next improvement should be a narrow status-query decision record for tools that can provide authoritative external state; without that evidence, `interrupted_unknown` must not be converted to success or replayed automatically.

## Cycle 14: Outcome write failure must become unknown

The independent source audit found a concrete safety gap: after a tracked tool had run, `Agent.runTool` ignored errors from `Outcome` or `OutcomeOwned`. A physical side effect could therefore be followed by a normal failed/completed control path without a recoverable unknown record.

The smallest correction keeps the existing ownership boundary and adds an owned atomic transition. When the outcome write fails, the Agent returns `ErrOutcomeUnknown`; the ledger changes the running Run to `interrupted_unknown`, closes all open Intents for that Run as `interrupted_unknown`, releases the lease, and removes the stop request. A stale or non-owned worker cannot perform this transition. The live registry removes the Run only after the transition succeeds.

Evidence:

- `TestRunMarksUnknownWhenOutcomeRecordingFails` injects an Outcome failure through the real SQLite Store and verifies the returned error, Run status, and Intent status.
- The new recovery test and the existing process-stop, owned-write, and stale-lease tests passed together.
- `go test ./internal/agent ./internal/run -count=20 -timeout=300s` passed; tool, parallel, and taskgraph focused packages passed.
- `go test ./... -count=1 -timeout=420s` passed for cmd/createcode, all internal packages, and ui; cmd/createcode took 138.644 seconds.
- `go vet ./...` passed. `git diff --check` reported only the repository's existing CRLF conversion warnings.
- The baseline comparison still reports zero tracked deletions/renames. The trace CSV Git blob matches baseline `120c46a73012982659d127f5ec1a8b47cdc3cc43`.

Independent review also identified unresolved boundaries: the fixed seven-node evaluator is not yet a checked-in reproducible harness, mutable MCP tools configured with `approval:"never"` are not covered by the Intent/Outcome ledger, queue jobs and Agent Runs have not been crash-tested as one state machine, and the Director script's `finish` path needs an ownership test. These are findings, not inferred failures; they remain separate next-cycle candidates. The real CLI filesystem write trial remains valid from Cycle 12, but this cycle did not claim new paid-provider or semantic-model quality evidence.

Cycle decision: keep the conservative unknown transition and no automatic replay. Do not add a generic status-query or retry until a tool-specific operation ID, request fingerprint, and authoritative read-only status source are available. The next highest-value measurement is the reproducible fixed-DAG harness with a final-state oracle, followed by the mutable-MCP ledger boundary.

## Cycle 15: reproducible seven-node DAG evaluator

The evaluator's missing-evidence finding was addressed with a checked-in test harness at `internal/parallel/fixed_dag_eval_test.go`. It uses the existing `parallel.Run` API and fixes the seven-node graph, dependency structure, 70-token budget, 10-token admission reserve, 12ms deterministic task delay, final-state oracle, physical-effect counter, and one retry injection. It does not change scheduler production code.

Measured with the same fixture for 10 runs per condition:

- sequential `max=1`: median 86.2473ms;
- bounded parallel `max=2`: median 61.6185ms;
- measured speedup: 1.40x;
- both conditions: 7/7 done, usage known, 70 settled tokens, 7 physical effects;
- injected retry at node E: two attempts, one physical effect, 70 settled tokens.

`go test ./internal/parallel -run 'TestFixedSevenNodeDAG' -count=5 -timeout=180s` passed, and a verbose single run reproduced the metrics above. The harness proves scheduler dependency/order, bounded parallel execution, budget accounting, retry observability, and the local oracle. It does not prove model semantic quality, provider cost, CLI/HTTP integration, or arbitrary external side-effect idempotency.

The baseline comparison remains unchanged: tracked deletion/rename count is zero and the trace CSV Git blob remains `120c46a73012982659d127f5ec1a8b47cdc3cc43`. The next candidate is a mutable MCP tool ledger test; it must first establish whether `approval:"never"` is intended to mean read-only or whether the tool contract needs an explicit side-effect classification. No generic assumption will be made from the fixed-DAG result.

## Cycle 16: approval policy is separate from side-effect tracking

The independent source audit identified that native MCP tools configured with `approval:"never"` had `RequiresApproval=false`, and therefore were outside the Agent's Intent/Outcome tracking condition even though the MCP protocol did not provide a reliable read-only guarantee in the current model. The policy means “do not ask for interactive approval”; it is not evidence that the remote tool is side-effect-free.

The Agent now recognizes an optional `TracksSideEffects() bool` capability separately from `RequiresApproval()`. Native MCP tools opt into tracking conservatively while retaining their configured approval behavior. This adds audit/recovery coverage without turning `approval:"never"` into an approval prompt.

Evidence:

- `TestRunTracksSideEffectToolWithoutApproval` confirms an unapproved but side-effect-tracked tool creates both Intent and successful Outcome rows.
- `TestMCPApprovalNeverStillTracksSideEffects` confirms a native MCP tool does not request interactive approval but remains tracked.
- Both tests passed 20 repetitions.
- A first full-suite run exposed an existing Windows child-process termination race (`TerminateProcess: Access is denied`) in the process-stop test. The test now falls back to `taskkill.exe` only when the direct kill fails; this is test cleanup, not product recovery behavior.
- After the test-only stabilization, `go test ./... -count=1 -timeout=420s` passed for all packages including cmd/createcode, internal, and ui; cmd/createcode took 139.894 seconds. `go vet ./...` passed and `git diff --check` reported only existing CRLF conversion warnings.

The baseline comparison still reports zero tracked deletions/renames and the trace CSV blob remains `120c46a73012982659d127f5ec1a8b47cdc3cc43`. This cycle does not claim that every MCP tool is idempotent or that its remote state can be queried; it only closes the ledger-coverage gap. The next safe candidate remains the Director `finish` ownership race or queue-job/Agent-run crash linkage, selected by which can be reproduced without changing production behavior broadly.

## Cycle 17: Director finish ownership guard

The source audit found that Director `finish` validated the active task and stop state but did not validate the attached runner identity. A stale or unrelated process could therefore attempt to complete an active cycle whenever `activeRunner` was present.

The transition now requires `Test-RunnerOwnsTransition` when an active runner record exists. Legacy/manual fixtures with no attached runner retain their existing behavior; an attached but stale or non-parent runner cannot finish the cycle. A PowerShell regression fixture uses a dead process identity and verifies that `cyclesCompleted` and `currentCycle` remain unchanged.

Evidence:

- `pwsh -NoProfile -File scripts/autonomy/director.test.ps1` passed: `Director harness: PASS`.
- The harness covered continued cycles beyond retired caps, legacy stop migration, separate Developer/Reviewer contexts, authentication preflight, safe state transitions, lock/journal/restart recovery, and the new stale-finish-owner rejection.
- No production CreateCode Go behavior was changed in this cycle, and no external provider or remote state was used.

The feature comparison remains unchanged: tracked deletion/rename count is zero and the trace CSV Git blob matches baseline `120c46a73012982659d127f5ec1a8b47cdc3cc43`. Queue job/Agent Run crash linkage, packaged Browser/Wails behavior, semantic model quality, and provider cost remain unverified. The next bounded candidate is queue/Agent correlation only if it can be tested with a disposable local worker; otherwise stop this line and retain the evidence as an open boundary.

## Cycle 18: queue jobs and Agent Runs share a parent-child ledger link

The queue/Agent audit found that a queue job supplied the durable stop ID while the Agent independently created an unrelated Run. The existing ledger already supported parent-child Runs, so the queue path now passes the job ID as a parent only when creating a new Agent Run. HTTP LRO adoption and ordinary CLI Runs retain their existing paths.

`Agent` supports an optional parent Run ID and uses `BeginChild` when the ledger provides it. `LiveStore.BeginChild` mirrors the existing Begin/Adopt callbacks so Goal, Done, turn, and stop metadata are still written under the child lease. The synchronous queue integration now records the Agent Run as a child of the completed `kind=job` row.

Evidence:

- `TestRunLinksToParentRun` verifies the child relation and completed status against a real SQLite ledger.
- `TestPromptEndpointAcceptsGoalPlanAndPersistsIt`, including the queue-parent assertion, passed 20 repetitions with the existing unmet-goal endpoint test and queue tests.
- The first integration attempt exposed a real metadata regression: `LiveStore.BeginChild` did not invoke `OnBeginOwned`, leaving Goal/Done metadata empty. Adding the callback path fixed it before the final gate.
- `go test ./... -count=1 -timeout=420s` passed after the fix for all cmd/createcode, internal packages, and ui; cmd/createcode took 139.364 seconds. `go vet ./...` passed.
- `git diff --check` reported only existing CRLF conversion warnings. Baseline deletion/rename count remains zero and the trace CSV Git blob still matches `120c46a73012982659d127f5ec1a8b47cdc3cc43`.

This proves ledger correlation for the tested synchronous queue path, not crash recovery of both rows at every boundary. A disposable worker-stop injection, job status and child Run status after restart, and external side-effect classification remain the next recovery evidence. No paid provider or remote state was used.

## Cycle 19: linked queue/child recovery classification

The queue/Agent relationship is now covered at the recovery state-machine level. A disposable SQLite fixture enqueues and claims a `kind=job` row, creates a linked child Agent Run with an owned `write` Intent, then advances time past both leases. `PrepareRecovery` classifies the child as `interrupted_unknown` with its open Intent, marks the stale job failed, and preserves `child.ParentRunID == jobID`.

`TestPrepareRecoveryKeepsJobAndChildRunLinked` passed 20 repetitions. This verifies that the two durable records are not confused or silently merged during reconciliation, while still exposing both outcomes for UI/manual recovery. It does not replace a real worker process kill or packaged Wails restart test; those remain unverified. No production code changed in this cycle.

The feature comparison and local-provider boundary are unchanged: no tracked deletion/rename, trace CSV blob match, no paid provider. Further queue recovery repetition should stop unless a worker-stop or restart test yields stronger evidence; the next high-value gap is semantic final-state grading on an actual CLI build task.

## Cycle 20: CLI semantic final-state gate

The real CLI build path now has a deterministic quality regression that separates the assistant's completion text from the workspace result. A disposable OpenAI-compatible provider first requested `write("result.txt", "wrong\\n")`, then on the bounded continuation requested `write("result.txt", "correct\\n")`. The application-side `--done` command searched the resulting file, so the first turn could not complete and the second turn completed only after the expected content existed.

Evidence:

- `TestRunDoneChecksFinalFileContent` passed 20 repetitions through `runCmd` in `--mode build` with the real Agent, workspace, ledger, tool registry, and local HTTP provider.
- The CLI made four provider calls across two bounded turns, ended with `stop=done`, and persisted two completed Agent Run rows with the newest run at `turns=2/2`.
- The final file was checked independently by the test as exactly `correct` after trimming the provider-supplied newline; the provider's first response text was not used as the quality verdict.
- Existing Done success, max-turn failure, and auto-continuation cases passed 20 repetitions. Focused `internal/core` and `internal/agent` Done tests also passed 20 repetitions.
- The complete `go test ./cmd/createcode -count=1 -timeout=420s` package gate passed in 135.139 seconds.
- `gofmt -d cmd/createcode/modes_test.go` produced no diff. `git diff --check` still reports only existing CRLF conversion warnings.

This closes one semantic final-state gap for a local filesystem artifact and keeps the application-side gate as the source of completion truth. It does not prove model quality for arbitrary tasks, multi-file invariants, external services, browser/Wails state, or provider cost. No paid provider was used. Further improvement should require a second independent artifact oracle or a real worker/restart boundary; adding generic model self-grading without an external final-state oracle would not add evidence.

## Cycle 21: bounded idempotency for identical file copy

The existing `write` tool skipped an identical-content write, but `copy` returned an error when the destination already contained the same file. A narrow change now treats `copy` as a no-op only when the destination is an existing regular file with identical bytes and identical permission bits. Different content, different mode, directories, symlinks, and `overwrite=true` retain their previous behavior. The source is not read before a mode mismatch is known, avoiding unnecessary I/O on an unsafe no-op candidate.

Evidence:

- The new regression initially failed with `destination already exists`; after the fix, `TestCopyToolSkipsIdenticalFileWithoutOverwrite` passed 20 repetitions and confirmed unchanged mtime, size, mode, and zero `beforeWrite` callbacks.
- `TestCopyToolRejectsIdenticalContentWithDifferentMode` is present but skipped on this Windows host because the filesystem does not expose distinct regular-file permission bits after `Chmod`; this boundary remains unverified here. Different-content and existing-directory rejection cases passed.
- `TestRunAvoidsIdenticalCopySideEffect` exercised the real CLI `runCmd` build registry with two model `copy` calls in one Agent Run. It passed 10 repetitions: two provider calls, two successful Intent rows, unchanged destination mtime, and no physical copy.
- `go test ./internal/tool -race -run 'TestCopyTool' -count=5 -timeout=240s` passed; `go test ./... -count=1 -timeout=420s` passed for all packages, with cmd/createcode taking 139.909 seconds; `go vet ./...` passed.
- The independent review required the mode/content/directory and actual-no-write evidence before acceptance. No paid provider or external API was used.

This reduces duplicate filesystem work for a precisely bounded `copy` case without claiming general tool idempotency. Move, edit, external APIs, MCP remote state, and crash-after-copy-before-Outcome remain outside the guarantee. If a future cycle cannot provide a real operation identity or authoritative resource oracle for those cases, further generic deduplication should stop.

## Cycle 22: real queue/child process-stop recovery

The previous queue recovery fixture used one process and advanced the clock synthetically. A disposable helper process now performs the durable sequence in a separate process: claim a queued job, create the linked child Agent Run, record an owned `write` Intent, and signal that boundary. The parent test then terminates the helper, reopens SQLite, and calls `PrepareRecovery`.

Evidence:

- `TestQueueChildProcessStopClassifiesBothRecords` passed once, 20 repetitions, and five `-race` repetitions.
- After the helper stopped, recovery classified the queue job as `failed`, the child Agent Run as `interrupted_unknown`, and its open `write` Intent as unknown; `child.ParentRunID` still pointed to the original job.
- The focused recovery set, `go test ./internal/run -count=1`, and the existing agent/run/tool/parallel/taskgraph integration set passed. No production queue behavior changed; this is a test-only process boundary.
- The helper uses only a temporary SQLite database, a temporary marker, and local process termination. No paid provider, external API, commit, push, or release operation was used.

This upgrades queue/child recovery from a synthetic lease-expiry fixture to a real process-stop evidence path. It still does not prove packaged Wails restart behavior, an actual provider interruption, or external side-effect status resolution. Those remain separate boundaries rather than reasons to replay unknown work.

## Cycle 23: provider disconnect after a filesystem side effect

The CLI now has a local HTTP-provider regression for the boundary where a tracked filesystem side effect has succeeded and the next provider response is lost. The provider returns one `write` tool call, closes the second response connection, and returns a final response only on the configured retry. The Agent retries the provider request without replaying the already completed tool call.

Evidence:

- `TestRunRetriesProviderDisconnectAfterSideEffect` passed once and 20 repetitions through the real CLI `runCmd` build path.
- The local provider was called exactly three times: tool response, disconnected response, retry. The final file was written once, the run completed with `stop=done`, and the ledger contained exactly one successful `write` Intent.
- The failed response emitted the existing unknown-usage warning. Persisted known usage was 10 input / 4 output tokens from the two successful provider responses; the failed request was not incorrectly counted as zero-known usage.
- Existing retry/unknown-outcome Agent tests passed 20 repetitions and `go vet ./cmd/createcode` passed. No paid provider or external API was used.

This proves the tested retry boundary does not repeat a completed local side effect, while preserving uncertainty about the disconnected request's usage. It does not guarantee safety for a provider response that is lost before the server's tool-call response is known, remote APIs without operation status, or arbitrary tools lacking an operation identity. The conservative retry/recovery boundary remains in place.

## Cycle 24: truncated tool response before Agent decoding

The local provider boundary is now tested one step earlier than Cycle 23. The provider sends a tool-call response whose usage fields are present but whose final JSON byte is missing, then returns the same complete tool call on the configured retry and a final response afterward. The Agent must reject the incomplete response before executing its tool call.

Evidence:

- `TestRunRetriesTruncatedToolResponseWithoutDuplicateSideEffect` passed once and 20 repetitions through the real CLI `runCmd` build path.
- The provider was called exactly three times. The final file was written once, the run completed with `stop=done`, and the ledger contained exactly one successful `write` Intent.
- The captured CLI warning explicitly reported that token usage could not be determined for one or more requests. Persisted known usage remained 10 input / 4 output tokens; the truncated request was not counted as zero.
- The retry request contained neither an assistant tool-call message nor a tool-result message from the failed response, so malformed provider output was not promoted into replay history.
- `go test ./cmd/createcode -count=1 -timeout=420s` passed in 123.260 seconds; the final `go test ./... -count=1 -timeout=420s` also passed, with cmd/createcode taking 142.513 seconds. `go vet ./...` passed. `git diff --check` reported only existing CRLF conversion warnings.

This closes the pre-tool local-response parsing boundary for the tested OpenAI-compatible HTTP shape. It does not prove provider-side operation identity, remote side-effect status lookup, packaged Wails restart behavior, or paid-provider cost. No production behavior changed in this cycle; the added evidence is test-only. Further retry work should stop unless it can cover a distinct boundary with an authoritative oracle.

## Cycle 25: MCP transport uncertainty reaches the Agent ledger

The source audit found a distinct side-effect boundary from the provider-response tests: an MCP server can accept a `tools/call` and perform an external effect, then close the transport before returning a result. The native MCP tool was tracked as a side effect, but a transport error was previously treated as an ordinary failed Outcome rather than an indeterminate one.

The smallest change adds a transport-level `ErrOutcomeUnknown` classification for MCP tool calls. JSON-RPC errors remain known errors; missing, malformed, or disconnected responses are unknown. The Agent now propagates the underlying tool error only for this classification, records the run and open Intent as `interrupted_unknown`, and prevents ordinary completion or blind replay. Existing known tool errors continue to return their error result to the model and record `error`.

Evidence:

- `TestMCPNativeToolMarksDisconnectedCallOutcomeUnknown` uses a local HTTP MCP fixture that counts one accepted side effect, sends a truncated response, and closes the connection. It verifies the native tool returns the unknown classification.
- `TestRunMarksUnknownWhenToolTransportOutcomeIsUnknown` uses a real SQLite ledger and confirms one Intent, `interrupted_unknown` Intent outcome, `interrupted_unknown` Run status, and no ordinary failed/completed transition.
- `TestHTTPClientKeepsRPCErrorKnown` confirms a JSON-RPC `invalid arguments` response is not classified as unknown.
- The new MCP disconnect test passed 20 repetitions; the Agent/tool/MCP focused packages passed their normal gates, and the targeted `-race` set passed five repetitions.
- `go test ./... -count=1 -timeout=420s` passed for all packages, with cmd/createcode taking 140.460 seconds. `go vet ./...` passed.
- An isolated 10-run MCP package repetition had one existing Windows `TestUserConfigLockIsSharedAcrossWorkspaces` access-denied failure; that test passed five targeted repetitions and the final full suite passed. This is recorded as environment flakiness, not attributed to the MCP outcome change.

This closes the tested normal-Agent MCP transport boundary without claiming remote operation identity or status lookup. The parallel subagent path still creates an outer child Run but does not pass its ledger ownership into the Agent, so parallel MCP Intent persistence remains a separate open boundary. Token/cost measurement remains weak: only known synthetic usage and a cost proxy are available; no paid provider was used.

## Cycle 26: parallel subagents reuse the scheduler-owned child Run

The parallel path created a durable child Run in the scheduler, but the subagent Agent had no ledger or lease ownership. Its MCP side effects therefore could not be recorded in that child Run, and a second Agent Run would be the unsafe fallback if ledger wiring were added naively.

The application now passes the existing child Run and lease into the Agent as explicit ownership. The Agent uses that row directly, records tool Intents under it, and remains the owner of the terminal transition. The scheduler no longer tries to finish the same child a second time. This preserves the existing parent/child relation and avoids duplicate Run rows.

Evidence:

- `TestParallelSubagentMCPDisconnectPreservesUnknownLedgerState` uses a real `runSubagent`, local OpenAI-compatible provider, local trusted MCP HTTP server, and SQLite ledger. The provider call count is 1, MCP `tools/call` count is 1, simulated external effect count is 1, and the ledger contains exactly parent plus child Run.
- The child retains `ParentRunID`, becomes `interrupted_unknown`, and has exactly one MCP Intent with `interrupted_unknown` outcome. No automatic replay occurs.
- The integration test passed 20 repetitions and five `-race` repetitions. Agent/core integration tests passed 10 repetitions.
- `go test ./cmd/createcode -count=1 -timeout=420s` passed in 141.627 seconds; the final `go test ./... -count=1 -timeout=420s` passed all packages, with cmd/createcode taking 250.772 seconds. `go vet ./...` passed.
- The baseline comparison still shows zero tracked deletions/renames and the trace CSV hash remains `120c46a73012982659d127f5ec1a8b47cdc3cc43`. `git diff --check` reported only existing CRLF conversion warnings.

This closes the tested parallel-to-Agent local ledger boundary, not remote operation status resolution or packaged Wails restart. The next independent measurement candidate is the evaluator's context-compaction A/B benchmark for token and cost-proxy efficiency; do not call its result real provider cost without a pricing source.

## Cycle 27: context compaction A/B measurement

The Independent Evaluator identified token/cost measurement as the weakest current axis. A deterministic in-process benchmark now compares the existing Agent compaction path with compaction disabled over the same 36-message history and 12 sequential Runs. The completer returns the same final quality value and explicit usage derived from a documented proxy estimator; no network, CLI, filesystem side effect, DAG scheduler, or paid provider is involved.

Evidence:

- `TestCompactionEvaluationUsesKnownProxyMetrics` passed 20 repetitions and five `-race` repetitions.
- Both conditions returned `done` for all 12 Runs, with `UsageUnknown=false` and no unexpected retry. Compacting added three summary calls (12 calls without compaction versus 15 with it) but reduced known proxy tokens from 6732 to 2454, a 63.5% reduction.
- The same value is reported as `proxy_cost` only because the fixed completer's deterministic usage is used as a cost proxy. It is not provider billing, and no price was assumed.
- The benchmark is an evaluator of the existing configurable compaction behavior, not a default-policy change. Its wall-time output is not treated as a provider latency result because the completer is in-process and deterministic.

The result supports using compaction for long-lived repeated tasks when the summary quality gate is independently checked, but it does not prove semantic preservation for arbitrary model summaries. The next quality extension should use a fixed fact-recall oracle or a real local model; blindly enabling compaction globally would be an unsupported change. Remote operation status, packaged Wails behavior, and real provider cost remain unverified.

## Cycle 28: fixed fact-recall quality oracle for compaction

The token reduction in Cycle 27 was not sufficient evidence of semantic quality because the completer returned a fixed final value. A separate oracle now places a critical decision (`operation key op-42`) in old history and checks the resulting Agent history independently of the final reply.

Evidence:

- `TestCompactionFactRecallOracleDetectsLoss` passed 20 repetitions and five `-race` repetitions.
- With compaction disabled, the fact remains. With compaction enabled and a summary that preserves the fact, it remains. With compaction enabled and a summary that omits it, the oracle fails the quality check. This proves the evaluator can distinguish token-saving success from semantic loss.
- The test uses no model self-grading, network, filesystem, or paid provider. The final response is fixed; the oracle reads the persisted-in-memory Agent history directly.

Decision: do not add a generic production compaction quality gate or enable compaction globally from this evidence alone. Compaction remains useful and configurable, but a real task needs a task-specific acceptance oracle (or a validated local model) before its summary can replace older context. The next safe task is to apply this oracle pattern to a real local CLI task with a multi-file invariant, or stop compaction work if no independent oracle is available. Remote operation status, packaged Wails behavior, and real provider cost remain unverified.

## Cycle 29: real CLI quality gate for a multi-file invariant

The fixed fact-recall oracle was extended to the existing local CLI build path. The test uses the real `runCmd`, Agent, workspace, ledger, tool registry, and local HTTP provider. The first bounded turn writes `app.txt=ready` but `config.txt=stale`; the second writes `app.txt=ready` and `config.txt=current`. The application-side `--done` command requires both final states, so the first incomplete pair cannot be accepted from the model's completion text.

Evidence:

- Added only `TestRunDoneChecksMultiFileInvariant` in the existing `cmd/createcode/modes_test.go`; no production behavior changed.
- The provider made four calls across two bounded turns. The final workspace contained both expected values, the run ended with `stop=done`, and the newest Run recorded `turns=2/2`.
- The focused test passed 20 repetitions and five `-race` repetitions.
- `go test ./... -count=1 -timeout=420s` passed all packages; `cmd/createcode` took 154.888 seconds.
- `go vet ./...` and `git diff --check` passed. Baseline comparison remains `deletions_or_renames=0`, and `docs/archive/createcode-trace-136.csv` has the same blob hash as baseline: `120c46a73012982659d127f5ec1a8b47cdc3cc43`.

Decision: this closes one multi-file local-artifact quality gap and confirms that the compaction/oracle direction can be grounded in an actual CLI task without enabling generic self-grading. It does not prove arbitrary semantic quality, external-service consistency, browser/Wails behavior, packaged restart, remote operation status, or provider billing. The next safe task is another task-specific oracle only if it covers a distinct invariant; otherwise compaction work should stop rather than accumulate generic gates. No paid provider was used.

## Cycle 30: feature-surface regression comparison against the prior baseline

The requested prior-versus-current comparison was extended beyond file deletion and the 136-feature CSV. The current `cmd/createcode/main.go` and `cmd/createcode/serve.go` were compared with baseline `4bbd46088a39f93d97c58f214407c704430584c8` by the sets of top-level CLI cases, documented long flags, and `/api/v1/` route strings.

Evidence:

- `cli_cases_removed=0`: no baseline top-level CLI case disappeared.
- `cli_flags_removed=0`: no baseline long flag disappeared from the current command help/source surface.
- `api_routes_removed=0`: no baseline `/api/v1/` route string disappeared from the current server source.
- The earlier tracked deletion/rename comparison remains 0, and the 136-feature CSV blob remains identical to baseline (`120c46a73012982659d127f5ec1a8b47cdc3cc43`).

Interpretation: no loss was found in the checked source-level feature surfaces. This is stronger than a file-only comparison but is still not product acceptance: it cannot detect a changed semantic contract, a disabled route behind another guard, browser behavior, packaged Wails behavior, or the 132 feature rows whose BehaviorVerification remains Not run. No code behavior was changed in this cycle; the result is an audit artifact and a basis for continuing the goal loop without claiming feature completeness.

## Cycle 31: parallel child quality gates and durable plan metadata

The parallel CLI previously accepted a child Agent run when the Agent returned a response without tool calls, even when the task had no application-side completion condition. The child Run also did not persist the parallel task's completion command or turn limit. The smallest application-side extension adds optional `done` and non-negative `max_turns` fields to each parallel task specification. When `done` is present, the child Agent uses the existing workspace evaluator and bounded continuation; the scheduler reports the task failed when the condition remains unmet. The child Run records the prompt as its Goal plus `DoneCmd` and `MaxTurns` while the scheduler-owned lease is active; an omitted turn limit is normalized to the Agent's effective minimum of one. Tasks without `done` retain the prior one-turn behavior.

Evidence:

- `TestParallelTaskDoneGateFailsUnmetQuality` uses the real `parallelCmd` path, a local OpenAI-compatible provider, a plan-mode task with `done: "exit 1"` and `max_turns: 2`, and SQLite. It proves two bounded provider turns occur, the task is reported failed with `goal completion condition was not met`, and the child Run retains Goal, DoneCmd and MaxTurns.
- `TestParallelTaskDoneGateCompletesWhenSatisfied` uses the same real path with `done: "exit 0"` and an omitted turn limit. It proves one provider turn is enough when the application-side condition passes and the child Run records the effective `MaxTurns=1` with `stop=done`.
- The existing `TestParallelSubagentMCPDisconnectPreservesUnknownLedgerState` still passes with the new ownership/plan recording path; no MCP effect is replayed.
- The two quality-gate tests passed 20 repetitions and five `-race` repetitions. The final post-normalization `go test ./cmd/createcode -count=1 -timeout=420s` passed in 239.293 seconds before this additional test-only success case; `go vet ./...` passed, and the new case passed in the focused repetitions.
- The first ordinary `go test ./... -count=1 -timeout=420s` run passed cmd/createcode and failed only at the pre-existing Windows-sensitive `internal/run/TestConcurrentAdoptOnlyOneWorker` with zero successful adopts; the focused test passed 20 repetitions and `go test ./internal/run -count=1` passed. A second ordinary full run instead hit `internal/agent/TestProcessStopLeavesUnknownIntentWithoutReplay` at `TerminateProcess: Access is denied`; that focused test passed five repetitions and once under `-race`. These are recorded as host/concurrency-sensitive evidence, not as passes.
- The serial integration run `go test ./... -p 1 -count=1 -timeout=420s` passed all packages, with cmd/createcode taking 240.706 seconds. Feature comparison remains CLI cases removed 0, CLI flags removed 0, API routes removed 0, tracked deletion/rename 0, and trace CSV hash equal to baseline.

Decision: parallel tasks can now opt into an application-side quality gate without changing existing task files, and their continuation plan is durable for status/recovery inspection. This does not add generic semantic grading, remote side-effect status lookup, or Browser/Wails acceptance. The remaining full-suite parallel-process failures are host-sensitive and must not be hidden by retrying blindly; keep the serial result and focused evidence separate. No paid provider was used.

## Cycle 32: real parallel build quality gate and write approval

The first actual build-mode parallel quality-gate run exposed a separate application defect: `parallel --yes` created a build worktree but still gave the child Agent the non-interactive deny approver, so a requested `write` was rejected and the artifact condition could never become true. The fix keeps plan children read-only and applies the same policy-aware automatic approval used by `run --yes` to build children. This makes the flag's workspace-write confirmation and tool approval semantics consistent.

Evidence:

- `TestParallelBuildUsesWorktreeAndArtifactQualityGate` uses the real `parallelCmd` path, a temporary committed Git repository, a local OpenAI-compatible provider, a build task with `done` set to the final file-content condition, and `--yes`. The provider first requests `write result.txt`, then returns a final response. The test verifies the file exists in the assigned worktree with the expected content, the task is reported `done`, and the child Run is completed with a recorded quality condition.
- Before the fix, the same scenario made three provider calls, left no `result.txt`, and ended with `goal completion condition was not met`; the child Run stopped at `max-turns`. This is observed failure evidence, not an inferred defect.
- After the fix, the focused build/quality set passed five repetitions and once under `-race`. The complete `go test ./cmd/createcode -count=1 -timeout=420s` package gate passed in 169.068 seconds. `go test ./... -p 1 -count=1 -timeout=420s` passed all packages, with cmd/createcode taking 242.257 seconds. `go vet ./...` and `git diff --check` passed; the latter reported only existing CRLF conversion warnings.
- The prior feature-surface comparison was rerun after the fix: CLI cases removed 0, long flags removed 0, `/api/v1/` routes removed 0, tracked deletions/renames 0, and the trace CSV hash remained identical to baseline (`120c46a73012982659d127f5ec1a8b47cdc3cc43`).

Interpretation: one real parallel build path now proves worktree creation, write approval, and artifact-based completion together, while preserving the existing read-only behavior for non-build tasks. This still does not prove arbitrary semantic quality, multiple concurrent build tasks with conflicting edits, browser/Wails acceptance, packaged restart behavior, remote operation status, or provider billing. The next loop should use the implementation with a distinct independent parallel benchmark or a real local/provider task; repeated synthetic tests without a new oracle should stop. No paid provider or external API was used.

## Cycle 33: real independent parallel build comparison

The previous cycle proved one build task end to end, but not whether two independent tasks actually benefit from parallel execution. A disposable integration regression now runs the same two build tasks twice: once with `--max 1` and once with `--max 2`. Both use separate Git worktrees, the same local OpenAI-compatible provider behavior, the same artifact-content quality conditions, and the same known synthetic usage. The test checks final files and child Run state rather than trusting the completion text.

Evidence:

- `TestParallelIndependentBuildsPreserveQualityAndReduceElapsedTime` passed five repetitions and once under `-race`. In every run, both tasks were `done`, each child Run was completed, each worktree contained the expected artifact, each task used 14 known synthetic tokens, and each task performed one physical write. No duplicate artifact write was observed.
- The five repeated serial/parallel comparisons produced parallel speedups of approximately 1.06x–1.12x, with a median near 1.10x. This includes worktree and ledger overhead; it is not a provider-latency or production-cost measurement. The local provider deliberately added a fixed 40 ms response delay and no paid API was used.
- The new benchmark was included in `go test ./cmd/createcode -count=1 -timeout=420s`, which passed in 169.224 seconds. `go vet ./...` passed and `git diff --check` reported only existing CRLF conversion warnings.

Interpretation: independent worktrees and application-side artifact gates preserved quality and duplicate-write safety while yielding a modest measured wall-time improvement. The result does not justify increasing the default parallel limit: fixed worktree/ledger costs consume much of the gain, and the benchmark is still a local provider proxy. A further optimization should require a distinct measured bottleneck and must recheck quality, token usage, and conflict/recovery behavior; otherwise this branch of improvement should stop. Browser/Wails, packaged restart, remote operation status, real provider billing, and arbitrary semantic quality remain unverified.

## Cycle 34: parallel build worktree recovery after MCP transport loss

The recovery axis now includes the build subagent path with an assigned Git worktree. A local MCP server accepts `tools/call`, increments a simulated external-effect counter, returns a truncated response, and closes the transport. The provider emits only that MCP tool call. The test uses the scheduler-shaped parent/child Run ownership passed into `runSubagent`, then inspects the durable ledger and retained worktree.

Evidence:

- `TestParallelBuildMCPDisconnectPreservesUnknownRecoveryState` passed once, five repetitions with the related parallel quality benchmark, and once under `-race`. The provider request count and simulated MCP effect count were exactly one each; no tool replay or second provider call occurred.
- The child Run remained linked to its parent and was classified `interrupted_unknown`; its single MCP Intent had the same unknown outcome. The parent was explicitly finalized as failed, and the assigned worktree remained present for review/recovery rather than being silently deleted.
- The focused package and full `go test ./cmd/createcode -count=1 -timeout=420s` package gate passed in 154.697 seconds. `go vet ./...` passed and `git diff --check` reported only existing CRLF conversion warnings.

Interpretation: the tested build-subagent boundary preserves the conservative rule for an accepted external effect with an unknown transport result: do not replay, retain the evidence, and expose the parent/child distinction. This is not proof of packaged Wails restart recovery, remote operation-status lookup, or every `parallelCmd` MCP trust configuration; the test deliberately uses a preassigned worktree so its trust grant is explicit and path-bound. No paid provider or external API was used.

## Cycle 35: bound repeated unavailable-tool requests

The full `parallelCmd` MCP trust boundary revealed a distinct efficiency defect. When a build worktree contains an MCP definition but no path-bound trust grant, the MCP tool is correctly not registered. If the provider nevertheless repeats the same unavailable MCP tool call, the Agent previously returned an error message to the model for every step until the generic 25-tool-step limit. This was safe from the tested side effect, but it wasted requests and obscured the actionable failure.

The smallest fix adds a per-Run counter for the same unknown tool and arguments. The third consecutive identical unknown request terminates the Agent with an explicit error; the counter resets at the start of every Run. This does not grant MCP trust or execute an unavailable tool.

Evidence:

- Before the fix, `TestParallelUnknownToolStopsBeforeMaxToolLoop` reproduced 25 provider calls and 175 known synthetic tokens, ending with `exceeded 25 tool steps`.
- After the fix, the same real `parallelCmd` build/worktree path made 3 provider calls and 21 known synthetic tokens, ending with `unknown tool "mcp__demo__remote" repeated 3 times`. This is an 88% reduction in the measured request-token proxy for this failure mode.
- `TestUnknownToolLoopIsBoundedAndResetPerRun` proves the counter does not leak between Runs. The focused test passed five repetitions; the focused race set including parallel quality, MCP recovery, Done gates, worktree quality, and independent parallel timing passed; `internal/agent` and `cmd/createcode` full package gates passed.
- `go test ./... -p 1 -count=1 -timeout=420s` passed all packages after the production change. `go vet ./...` passed and `git diff --check` reported only existing CRLF conversion warnings.

Interpretation: a configuration or model mismatch now fails fast enough to reduce token/time waste without weakening the trust boundary or replay policy. The counter only covers identical consecutive unknown tool calls; different unavailable tool names or arguments remain bounded by the existing max-step limit. Real provider billing, semantic quality of the provider's recovery choice, and full MCP trust propagation into `parallelCmd` worktrees remain unverified.

## Cycle 36: fixed DAG remeasurement and stop decision

After the Agent-loop change, the fixed seven-node DAG benchmark was rerun to check that the efficiency guard did not alter scheduler quality, retry effects, or token accounting.

Evidence:

- `TestFixedSevenNodeDAGBenchmark` ran 10 sequential and 10 max-2 parallel executions. Sequential median was 85.8517 ms, parallel median 61.5706 ms, speedup 1.39x, known tokens 70, and physical effects 7. The previous recorded baseline was 86.2473 ms / 61.6185 ms / 1.40x, so the result is materially unchanged within this local benchmark.
- `TestFixedSevenNodeDAGRetryKeepsEffectCountObservable` confirmed the injected retry node attempted twice but produced one physical effect, with known tokens still 70.

Decision: stop generic fixed-DAG scheduler tuning for now. The benchmark provides stable evidence for the current parallel path, but not enough benefit to justify another scheduler change. The next useful loop must target budget-unknown behavior or an independent semantic-quality oracle using a local/no-cost provider; real provider billing, browser/Wails acceptance, and arbitrary semantic quality remain unverified. No paid provider or external API was used.

## Cycle 37: full parallel budget-unknown fail-closed evidence

The existing scheduler budget tests covered unknown usage at the package level, but the integrated `parallelCmd` path had not simultaneously verified the JSON report, shared-budget stop, and parent/child ledger state. A disposable local provider now accepts one request and closes the connection before a response; the task runs with a finite `CREATECODE_BUDGET` and zero retries.

Evidence:

- `TestParallelUnknownUsageFailsClosedWithLedgerEvidence` passed five repetitions and once under `-race`. The provider was called exactly once; no retry or second task request was admitted.
- The real JSON report marked `usage_incomplete=true`, the task `failed`, and known `total_tokens=0`. The command returned non-zero rather than treating the task as successful.
- The SQLite ledger contained the parent and child Run, and neither remained `running` after the unknown-usage failure. The test captured the warning that reported usage as a lower bound.

Decision: retain the current fail-closed budget behavior; no production change is justified by this cycle. This closes the integrated unknown-usage accounting evidence, not provider billing, exact cost, semantic quality, or packaged restart recovery. The next meaningful task is an independent semantic-quality oracle or a distinct real side-effect status query; repeated budget tests without a new boundary should stop. No paid provider or external API was used.

## Cycle 38: compiler-backed quality gate and concurrent output safety

The prior build quality test checked an artifact condition, but that condition alone could accept syntactically invalid source. This cycle changed the disposable integration case so the task's `done` condition is an actual `go test ./...` command in a committed temporary repository. The local provider first writes invalid Go, observes the failed quality command, then writes the corrected file. The test verifies the final source and durable child Run state rather than trusting the final chat response.

Evidence:

- `TestParallelBuildGoTestQualityGate` passed five ordinary repetitions and once under `-race`. The same real `parallelCmd` path used a build worktree, `--yes`, two bounded turns, four local provider calls, and 28 known synthetic tokens. The first invalid source did not satisfy the compiler-backed gate; the second turn wrote `package main` with a valid `main` function, after which the task became `done` and the child Run completed with stop reason `done`.
- The first race run exposed a separate real execution-boundary defect: `go test ./...` can write stdout and stderr concurrently, while the shared `limitedBuffer` was not synchronized. The minimal fix adds a mutex around bounded writes, and `TestLimitedBufferConcurrentWrites` reproduces the concurrency shape. The internal tool race test passed, and the quality-gate race test passed after the fix.
- The complete `go test ./cmd/createcode -count=1 -timeout=420s` package gate passed in 148.136 seconds; `go test ./internal/tool -count=1 -timeout=180s` passed; `go vet ./...` passed; `git diff --check` had no whitespace errors and only existing CRLF conversion warnings. No paid provider or external API was used.

Interpretation: compiler-backed completion is stronger evidence than file-content matching and catches a class of false-positive quality results. The mutex fix prevents concurrent quality-command output from corrupting the bounded capture path. This still does not prove arbitrary semantic quality, real provider billing, browser/Wails acceptance, packaged restart behavior, or remote side-effect status. The feature-surface comparison from the preceding cycles remains unchanged: no CLI case, flag, API route, tracked deletion/rename, or trace identity was removed by the loop changes. The next cycle should use a distinct semantic oracle or stop; repeating the same compiler gate without a new boundary has no expected benefit.

## Cycle 39: behavior-level quality gate

Compiler success alone does not prove that the generated program satisfies its intended behavior. A second disposable integration case keeps the same real `parallelCmd` and bounded two-turn path, but commits a test that requires `answer()` to return `ready`. The provider first writes a compilable implementation returning `stale`, then writes the corrected implementation after the quality command fails.

Evidence:

- `TestParallelBuildBehaviorQualityGate` passed five ordinary repetitions and once under `-race`. The first implementation compiled but failed the committed behavior test, so the task was not accepted; the second implementation passed `go test ./...`, after which the task became `done`. Provider calls were exactly four per run, with two bounded turns, and the final worktree contained `return "ready"`.
- The test inspected the parent/child SQLite ledger and required the child to be completed with stop reason `done` and two turns. It did not trust the model's `finished` response as a quality signal.
- The full `go test ./cmd/createcode -count=1 -timeout=420s` package gate passed in 149.456 seconds after adding the case. The earlier `go vet ./...`, `internal/tool` full test, and race evidence remain valid; no paid provider or external API was used.

Interpretation: the application-side `done` command can reject a syntactically valid but behaviorally wrong artifact when the task supplies an executable acceptance test. This is evidence for task-specific semantic quality gates, not a generic model-quality score. Arbitrary product semantics, real provider billing, Browser/Wails acceptance, packaged restart, and remote side-effect status remain unverified. Continue only with a distinct oracle or real local task; do not repeat this same fixture merely to accumulate runs.

## Cycle 40: built CLI process-boundary use

The previous behavior oracle exercised `runCmd` inside the test process. To verify actual use more strongly, this cycle builds a temporary `createcode` executable and invokes it as a separate process with the explicit `run` subcommand, a local OpenAI-compatible provider, a disposable workspace, and `--done go test ./...`. The provider first returns a compilable but behaviorally wrong implementation, then returns the corrected implementation after the first quality check fails.

Evidence:

- `TestBuiltCLIExecutesBehaviorQualityGate` passed once, three ordinary repetitions, and once under `-race`. Each built executable run made exactly four provider calls across two bounded turns, exited successfully, left `main.go` returning `ready`, and persisted two Run rows whose newest Run was `completed` with stop reason `done` and two turns.
- The first attempt used root-level flags without the explicit `run` subcommand and exited with the CLI usage code. This was an invocation-contract error in the new test, not a product defect; adding `run` made the same built binary path succeed. The corrected command is now part of the regression.
- The affected package gate `go test ./cmd/createcode -count=1 -timeout=420s` passed in 189.361 seconds. `go vet ./...` and `git diff --check` passed. No paid provider or external API was used.

Interpretation: a built CLI process, not only an in-process helper, now demonstrates bounded continuation, executable behavior quality, and durable Run completion against a no-cost local provider. This still does not prove real provider billing, arbitrary product semantics, Browser/Wails acceptance, packaged restart, or remote side-effect status. The feature comparison remains unchanged, and unrelated dirty worktree changes were preserved. The next useful cycle requires a different real boundary or recovery/status query; repeating this fixture is not justified.

## Cycle 41: built CLI recovery after provider disconnect

The process-boundary quality case did not cover an accepted local side effect followed by an unknown provider response. This cycle builds and runs the CLI as a separate process with `CREATECODE_RETRIES=1`. The local provider returns one `write`, closes the connection on the next request, then returns a final response on the retry. The test checks the artifact, Run, usage, and tool-Intent ledger.

Evidence:

- `TestBuiltCLIRecoversProviderDisconnectWithoutDuplicateSideEffect` passed once, three ordinary repetitions, and once under `-race`. Every run made exactly three provider calls (tool response, disconnect, retry), produced one `result.txt` write with `stable`, and completed one Run with stop reason `done`.
- The SQLite ledger contained exactly one successful `write` Intent; no duplicate write Intent or second physical artifact was observed. Known usage was exactly 10 prompt and 4 completion tokens, excluding the failed transport request rather than treating it as known usage.
- The affected package gate `go test ./cmd/createcode -count=1 -timeout=420s` passed in 284.734 seconds. `go vet ./...` passed and `git diff --check` had no whitespace errors, only existing CRLF conversion warnings. No paid provider or external API was used.

Interpretation: at the built-CLI boundary, the current retry path preserves the no-replay rule for a completed local write while retaining conservative usage accounting. This is not proof of restart-after-process-crash, remote operation-status reconciliation, every external side effect, Browser/Wails recovery, or real provider billing. The next task should be a distinct restart/reconcile or remote-status boundary; repeating the same disconnect fixture is not justified.

## Cycle 42: built CLI restart classification after a completed side effect

Cycle 41 covered a lost response inside one live process. This cycle covers the same accepted side effect when the process itself disappears. The built executable runs a bounded goal with `--done` and a local provider that returns one `write` and then blocks on the second request. The test waits until that second request is in flight, kills the process, and checks the durable state before any recovery.

The pre-reconcile state is one `running` Run, exactly two provider calls, and `result.txt=stable`, so the crash point is after the physical write and before the next assistant response. The fixture then forces the process lease to expire (`expires_at=0`) instead of waiting the natural TTL, and invokes the built binary's `reconcile` and `orphans` subcommands. Recovery is classification only: it must surface the unknown boundary and must not rewrite the artifact.

Evidence:

- `TestBuiltCLIReconcileAfterProcessExitDoesNotReplaySideEffect` passed once (10.83s) and `-count=3` (15.240s package time). Both the test's own `go build` and the CLI run succeeded; no assertion fired.
- `reconcile` printed `marked interrupted_unknown: 1 run(s)` and `orphans` printed `interrupted (unknown) runs: 1`. The Run became `interrupted_unknown`; its single `write` Intent stayed `success` with no second Intent, and `result.txt` was unchanged.
- `go vet ./...` passed (4.2s); `gofmt -d cmd/createcode/modes_test.go` produced no output; `go test ./... -p 1 -count=1 -timeout=600s` passed every package in 415.7s through the ordinary invocation (no EXIT=-1 fallback); `git diff --check` reported only the existing CRLF conversion warnings.
- This cycle is test-only; no production behavior changed. The working tree kept the other workstream's UI edits intact (same six modified and two untracked entries before and after).

Interpretation: at a built-CLI process boundary, an abrupt death after a completed local write and before the next response is classified honestly as `interrupted_unknown`, exposed by `reconcile`/`orphans`, and not replayed. The evidence is weaker than a natural failure in two ways: lease expiry was forced rather than waited out, and the kill is a hard process termination rather than a packaged desktop shutdown. Remote operation-status lookup, provider billing, Browser/Wails recovery, and arbitrary semantics remain unverified.

Decision: stop this restart/reconcile line. Repeating the fixture adds no new oracle, and the natural-TTL variant would only re-measure timer constants. The next useful work is either an authoritative remote operation-status query (a distinct oracle) or a product-level goal continuation feature whose safety can be proven without resolving unknown outcomes.

## Cycle 43: audit policy selection and current product gate

The attached goal-loop audit was compared with the current implementation before continuing. The audit's durable, app-owned goal state, application-side quality gate, no-replay treatment of unknown effects, and stop-on-uninformative-progress rules are adopted as the operating policy. The existing Run ledger, leases, bounded continuation, `--done` quality command, and `interrupted_unknown` classification remain the execution mechanism; the audit's generic meta-prompt is not substituted for product behavior.

Evidence:

- The current Codex goal already describes the CreateCode readiness and OpenCode migration objective, but its lifecycle status is `blocked`; this interface cannot reactivate or edit a blocked goal. The repository Director state is also stale (`stopped` on `autonomy/createcode-release-readiness`), while the checked-out branch is `autonomy/goal-loop-hardening-20261023`. No state transition was forged against that mismatch, and the interrupted OpenCode Run was not replayed.
- `go test ./cmd/createcode ./internal/... ./ui -count=1 -timeout=600s` initially exposed a flaky `internal/run/TestConcurrentAdoptOnlyOneWorker` under package parallelism. The test helper used unlimited SQLite connections unlike the production session store. After aligning its connection limit and busy timeout with production, the test passed 1,000 serial repetitions and `go test -p 1 ./cmd/createcode ./internal/... ./ui -count=1 -timeout=600s` reported every package `ok`. The first parallel failure was not reproduced as a production defect.
- Frontend verification passed `npm test` (203 tests), `npm run check`, and `npm run build`; desktop verification passed `go test ./... -count=1 -timeout=600s`. `go vet ./cmd/createcode ./internal/... ./ui` and `git diff --check` also passed.
- The existing settings-panel browser E2E first selected an already-running Vite server on port 5173 and therefore inspected the wrong backend. Vite's test ports are now configurable through `CC_VITE_PORT` and `CC_BRIDGE_PORT`; rerunning against isolated ports passed the actual MCP/plugin settings UI, trust toggles, and browser page-error check. A screenshot was captured at `D:\CreateCode-build-check\createcode-settings-e2e.png` for local review.
- Diagnostics self-capture/polling was fixed in the current working tree and manually checked in the browser: the diagnostics endpoint no longer records itself, refresh is manual, and ordinary API requests are still recorded.

Decision: the audit is the better policy for governing continuation, while the current implementation remains the better execution mechanism. This is a broad component/build gate plus one settings-panel browser E2E, not verification of all 136 feature rows or every browser/Wails/API flow. The unverified feature ledger remains an acceptance blocker, so OpenCode migration must wait until the required CreateCode UI flows and state accounting are verified. First reconcile the stale Director state and provide a valid active goal lifecycle; never replay the existing interrupted Run. No OpenCode files were read or modified in this cycle.

## Cycle 44: diagnostics redaction and isolated browser workflows

The user updated the active Goal to require a debug mode, broad feature verification/fixes, then an OpenCode migration carried out through CreateCode. Work continues even if an internal status label says blocked; a blocked dependency does not end independent task execution. The Codex Goal API is not used to mark this work blocked or complete.

Diagnostics review found that valid JSON redacted sensitive field names but left credential-like text in ordinary string values. Structured JSON logs and malformed/truncated JSON could also retain quoted credential fields. Three synthetic regression cases reproduced these leaks before the fix. Recursive JSON redaction now sanitizes sensitive-key values and credential-like text in every string leaf; the text fallback recognizes quoted JSON keys and truncated values.

Evidence:

- `go test ./cmd/createcode -run '^TestDiagnostic' -count=1` passed, as did the same diagnostic tests under `-race`.
- `go test ./cmd/createcode -count=1 -timeout=600s` passed the complete affected server package in 187.502 seconds; `go vet ./cmd/createcode` and `git diff --check` passed. Diff check reported only existing LF-to-CRLF warnings.
- The settings/Shell browser harness now assigns its server a temporary SQLite database and temporary user-config path. An earlier run had used the default database and displayed existing task metadata in its screenshot; the final isolated run showed an empty home and wrote no test sessions to the user's database.
- The final isolated browser run passed the plugin/MCP trust UI and Shell workflow: create a disposable session, use the Shell input UI to write one unique marker into that temporary workspace, verify the terminal output and exactly one file-side effect, switch panels and verify the Shell remained running, then stop it through the UI. The settings and Shell screenshots were inspected locally.
- Windows ConPTY sequential input, burst/resize, persistent-session, HTTP lifecycle, idempotent replay, partial-write unknown delivery, and SSE shutdown tests passed. These backend tests complement but do not replace the browser E2E.

Decision: diagnostics now provide stronger redaction evidence, and the Shell browser path has a reproducible isolated acceptance check. This closes neither the full feature ledger nor Windows Wails acceptance. The 136-feature trace still lists 132 behavior rows as `Not run`; Run lifecycle is the next high-value UI flow. Do not replay the interrupted OpenCode Run; continue to defer migration until CreateCode UI and state-accounting gates have adequate evidence. No OpenCode files were read or modified in this cycle.

## Cycle 45: Run cancellation and navigation invariants

The isolated fake-run browser scenario now exercises start, live status, explicit cancellation, durable history, and reload. It also hides/reopens the workspace pane and closes/reopens the session tab while the synthetic Run is active, querying the server ledger after each navigation action.

Evidence:

- `go test ./cmd/createcode -run 'TestDesktopBrowserHarness|Test.*Cancel|Test.*Run' -count=1 -timeout=600s` passed after the cancellation classification change.
- The browser E2E passed on the harness's isolated server at `127.0.0.1:18092`, with separate bridge/Vite ports, a disposable workspace, and no provider credentials. Hiding the workspace and closing the session tab each left the persisted Run `running`; reopening the tab restored the active UI. Explicit Stop then made the server record and UI show `cancelled`; reload retained that terminal state and one Run only.
- The first rerun mistakenly pointed the browser at port 18093 while the smoke harness listens on 18092. It received HTTP 401 from a different service and was terminated before browser/session creation. The corrected run used 18092 and passed; there was no write to a user database.
- The initial screenshots captured the running state with Stop available and the cancelled state after Stop; both were visually inspected. `node --check scripts/ui-e2e/run-lifecycle.mjs` and `git diff --check` passed (the latter only reported existing LF-to-CRLF warnings).
- During this test, the fake-run branch was confirmed to classify any returned error as `failed`, including `context.Canceled`. It now records `cancelled` for cancellation/deadline errors and keeps other runner errors as `failed`; the browser regression verifies this behavior.

Interpretation: the checked browser-development path now demonstrates Run start, navigation without implicit cancellation, explicit cancellation, and terminal-state persistence. TC-01 is only partially verified because marking a notification read while the Run is active was not exercised, and the fake runner is not a native Wails process. This does not close the rest of the 136-row feature ledger or qualify the OpenCode migration. The Codex Goal remains user-controlled and active; an internal `blocked` label is not used as a reason to stop. Continue with distinct unverified P0 flows, then reassess whether CreateCode evidence is sufficient for a user-approved CreateCode-mediated OpenCode task. No OpenCode files were read or modified in this cycle.

## Cycle 46: real SSE reconnect and event recovery in browser

The previous browser bridge stub returned only a keepalive comment for `/desktop-api/events`; it never connected the browser to CreateCode's actual event stream. Therefore earlier browser scenarios could not prove the XF-01 replay requirement. The local test bridge now proxies the authenticated API SSE stream, preserves `Last-Event-ID`, and offers loopback-only controls to interrupt the stream and hold/release event-history requests during a test. The stronger replay case also exposed a product defect: the backend emitted session-scoped `cancel` events, but the frontend EventSource neither subscribed to that event type nor rendered it.

Evidence:

- The browser E2E waited for initial session synchronization, delivered a prompt-accepted event and let the UI receive event ID 1, then interrupted its live SSE stream and held `/events/history` responses. A test controller cancelled the active run through the session API while the browser remained on that session. The server recorded the session-scoped `cancel` event as ID 2 while the UI did not show it.
- On reconnect, the bridge received `Last-Event-ID: 1`; CreateCode replayed ID 2. The browser displayed exactly one cancellation activity row while the history endpoint was still held. This proves recovery through the SSE stream rather than an API-history refetch. Releasing history then completed the normal saved-history sync.
- The frontend now subscribes to `cancel` for activity/state refresh and renders it as “Run cancellation requested.” A React DOM regression test covers the new activity row. `npm test` passed 204/204; `npm run check` and `npm run build` passed (the build retained the existing >500 kB chunk advisory).
- The integrated Run/SSE browser E2E passed against the isolated smoke server with a disposable session/workspace, local fake runner, and no provider credentials. It rechecked Run start, two Run cancellations (one during the outage and one through the UI), tab/pane navigation during a second live Run, durable terminal status, reload, and one row per Run. The stable running/cancelled screenshots were captured and visually reviewed.
- Initial attempts exposed a startup history-load race and that UI prompt submission itself refetches history. The test waits for initial synchronization, allows one live event to establish the browser's last ID, pauses history, and uses a controller API only to generate the event during the outage. This makes SSE replay independently observable.

Interpretation: XF-01 is verified in the browser-development path for `Last-Event-ID` forwarding, replay, and same-ID deduplication. Native Wails/WebView proxy behavior, server restart, retained-window replay gaps, and long-duration stream failure remain unverified. TC-01 remains partial because notification-read behavior during an active Run was not tested. The remaining CreateCode feature acceptance is still incomplete; do not start or replay the interrupted OpenCode task until sufficient CreateCode and state-accounting gates are evidenced. No OpenCode files were read or modified in this cycle.

## Cycle 47: notification read does not change an active Run

TC-01's remaining browser case was exercised with a real completion notification rather than a seeded database row. An isolated fake Run completed first and produced an unread notification. While the same session had a second Run in progress, the browser opened Home, displayed the unread notice, and the user action marked it read and navigated back to the session.

Evidence:

- The notification was created by a successful synthetic Run in the disposable CreateCode server. A subsequent UI-submitted Run was confirmed as `running` through both the status API and Run banner before interacting with the notice.
- The Home screenshot showed the independent active-task card and one unread completion notice. Clicking the notice updated its persisted `read_at`, returned to the task, and kept the second Run `running`; the test then stopped that Run explicitly and confirmed `cancelled`.
- The isolated browser E2E passed with temporary workspace/database state, local fake runner, and no provider credentials. Both unread and read screenshots were captured and visually reviewed. No OpenCode directory or data was accessed.

Interpretation: TC-01 is verified for browser-dev behavior across workspace pane/tab navigation and notification read. Native Wails/WebView process behavior remains unverified. This does not establish overall feature completeness or satisfy the native boundary before OpenCode migration. Continue with the highest-priority remaining CreateCode acceptance gap; do not replay the interrupted OpenCode Run.

## Cycle 48: native Wails launch and diagnostics surface

A fresh Windows Wails executable was built from the current checkout and launched against an isolated CreateCode server using a temporary SQLite database and a synthetic session-only token. Computer Use inspected the actual native window, Home, Settings, and Diagnostics; no OpenCode files or data were accessed.

Evidence:

- The app launched successfully on WebView2 155.0.4283.62 and displayed Home. Its status reported `API connected; events connecting`; the live-update state remained `Connecting live updates` throughout this observation. Native SSE delivery and native Run/notification behavior are therefore still unverified.
- Settings navigation and the Diagnostics panel worked in the native window. Enabling diagnostics through the UI showed local recording and captured 35 API entries in the panel. A later refresh showed 59 entries; the isolated server reported all observed finite API requests successful (200). No diagnostic payload was copied into the audit; diagnostic capture remains in the temporary test database and will be removed during cleanup.
- An initial panel read raced the asynchronous connection and showed disabled controls; after Refresh, the diagnostics state loaded and the controls became available. This was a test timing issue, not evidence of a product defect.
- The isolated server returned empty session/project/run lists, so this check does not establish behavior with real project data. It also did not submit a provider task or exercise any OpenCode operation.

Interpretation: native process startup, API connection, and diagnostics UI are verified for this built executable. The persistent `connecting` state is an unresolved native SSE acceptance gap, not a reason to stop unrelated work. Continue with XF-02 bridge integration review and then isolate the Wails streaming boundary. Do not replay the interrupted OpenCode Run.

## Cycle 49: XF-02 bridge request boundary over HTTP

The independent acceptance audit identified XF-02 as a safe next task. Existing checks exercised the bridge handler directly; the new regression test covers it through a real loopback HTTP client, the bridge HTTP server, and a local synthetic upstream.

Evidence:

- `go test . -run '^TestDesktopBrowserBridgeRejectsUntrustedInputsOverHTTP$' -count=1` passed from `desktop`.
- Cross-origin requests returned 403. External URLs, encoded traversal paths, and attempts to set Authorization through caller headers returned 400, and none reached upstream. A valid request reached the local upstream with only the configured synthetic bearer token; neither connection nor proxy responses included that token.
- The first test run failed because its assertion searched for the raw upstream JSON inside the outer JSON bridge envelope. The assertion was corrected to decode the envelope and compare the forwarded response body; the final focused run passed. This was a test assertion issue, not a product defect.

Interpretation: XF-02 now has HTTP-level bridge integration evidence in addition to unit tests. It does not establish packaged Wails/WebView request behavior; that remains separate. No OpenCode files or data were accessed, and the prior interrupted OpenCode Run remains untouched.

## Cycle 50: native Wails SSE root cause

The native Window showed a connected API but remained at `Connecting live updates`. The same symptom appears in earlier Wails acceptance notes. Inspection of the exact installed Wails dependency source (`internal/assetserver/webview/responsewriter_windows.go`, Wails v3.0.0-beta.30) established the transport limitation: its Windows response writer deliberately does not implement `http.Flusher`; it buffers the whole body and only hands it to WebView2 when the handler finishes. That makes the current long-lived SSE response through the Wails asset handler incapable of delivering its headers/events while the stream remains open. The HTTP-level bridge SSE test does not cover this WebView transport.

Decision: this is a confirmed framework/transport mismatch, not a reason to stop or to claim native SSE works. The proper next fix is a Wails-native event relay from the authenticated server SSE client into Wails `Events`, preserving event IDs, reconnect/replay behavior, and the browser-dev EventSource path. A polling-only fallback would delay updates and would not prove XF-01 recovery, so it is not accepted as the final fix.

Evidence limits: this cycle identifies the root cause from the locked dependency source and observed native UI; it does not implement or verify the native relay. TC-01 native lifecycle behavior and XF-01 Wails replay remain open. No OpenCode files or data were accessed.

## Cycle 51: Wails runtime event binding and native SSE recovery

The native SSE relay and its runtime hookup were implemented. A source inspection of Wails v3.0.0-beta.30's bundled `runtime.js` showed that importing the runtime returns the `Events` and `Window` APIs as module exports; the previous startup awaited the import but discarded those exports, while `App.tsx` looked for `window.wails.Events`. Thus the native relay handshake never ran and the view stayed on the asset-server `EventSource` path whose response buffering cannot stream.

Evidence:

- `desktop/frontend/src/startup.ts` now installs the imported Wails runtime modules on the app's `window.wails` object before React mounts, preserving any existing injected bridge properties. The startup test verifies the exports are present before render.
- Native Windows Wails uses a Go HTTP client with the configured bearer token and forwards typed events plus stream state over Wails `Events`. It retains `Last-Event-ID`, reconnects after drops, resets the cursor when the connection changes, and cancels the open stream when its server connection changes. Browser development continues to use its existing EventSource bridge.
- Computer Use launched the rebuilt executable against an isolated server on `127.0.0.1:18094`, with a temporary database and synthetic token. The native UI changed from `API connected; events reconnecting` / `Connecting live updates` to `Server connected` / `Live updates connected` after the runtime binding fix. No provider task was submitted and no OpenCode path was accessed.
- Focused Go tests passed for SSE parsing, event replay after `Last-Event-ID`, stream cancellation/switch to another server, and XF-02 bridge HTTP boundary; the same set passed under `go test -race`. Race detection first found a real closure capture race on the reconnect channel; the relay now captures the per-request channel immutably. It also exposed that the replay test had not simulated a dropped connection; the test now closes the first stream after its event.
- `npx tsx --test src/startup.test.ts` passed 3/3. `npm run check` and `npm run build` passed; Vite still reports the existing main-chunk-over-500KB advisory. The rebuilt native executable launched successfully.

Interpretation: XF-01 native transport hookup and connection status are verified. Event ID replay and server-switch cursor reset are verified in isolated Go HTTP tests, while actual native UI receipt of a newly generated server event and replay across a real native interruption remain open. TC-01 native Run lifecycle also remains open. No OpenCode files or data were accessed, and the interrupted OpenCode Run was not replayed.

## Cycle 52: ED-01 native editor conflict acceptance attempt

ED-01 remains a P0 acceptance gap: the existing React DOM test exercises an ETag 412 followed by a fresh read and three-way conflict presentation, but does not prove that an AI-originated write competes correctly with a user's unsaved edit in the native desktop app.

Evidence:

- Started an isolated `TestDesktopBrowserHarness` server with its synthetic runner and a private per-session workspace, then launched a rebuilt Wails executable using the test-only token. No provider credentials or external AI services were used.
- In the native UI, created a disposable session, ran its synthetic task, opened `example.go`, and entered an unsaved local edit (`local`). The native editor visibly showed its unsaved state. The planned second synthetic run would write `remote` to the same file through the CreateCode task path.
- Before submitting that second run, the required Computer Use `node_repl` initialization failed twice with `failed to write kernel assets: 指定されたパスが見つかりません。`, including after resetting the node kernel. Per the Computer Use recovery procedure, no stale screenshot coordinates or accessibility indexes were reused. The UI-level competing write and conflict presentation were therefore not completed.
- `npx tsx --test --test-name-pattern='Workspace rereads and three-way merges after a 412 before showing conflicts' src/features/workspace/workspace-save.test.ts` passed (1 test). This is React DOM evidence only; it does not upgrade ED-01 to verified.
- Source inspection shows the red workspace alert is rendered from `error || props.error`; the parent `props.error` is `workspaceError`, which is set by the `/changes` or `/diff` fetch. This narrows where to inspect the observed ownership warning but does not establish its triggering request or prove a product defect. No product change was made on this inference.

Disposition: keep ED-01 open and retry its native UI scenario when the prescribed Computer Use runtime is operational. The isolated app and smoke server have exited. No OpenCode files or data were accessed, and no interrupted OpenCode Run was replayed.

## Cycle 53: diagnostics redaction and frontend regression suite

While native Computer Use recovery is investigated independently, verification continued on the local diagnostics feature and the changed React client.

Evidence:

- `go test ./cmd/createcode -run '^TestDiagnostic' -count=1 -race` passed. This covers API request/response capture, diagnostics self-exclusion, token/cookie redaction in text and JSON (including structured/truncated JSON), and server-log redaction under the race detector.
- `npm test` in `desktop/frontend` passed all 204 tests. The suite includes settings, Home, localization, session recovery, SSE/event history, Shell delivery recovery, Editor 412 merge, Git state, and tab behavior.

Interpretation: these are local Go and React DOM regression results, not native Wails acceptance or evidence that every product feature works in its production environment. In particular ED-01 native concurrent-edit behavior and the underlying trigger for the temporary-workspace alert remain unverified. No OpenCode files or data were accessed.

## Cycle 54: DC-01 failed-response retry over HTTP

The independent acceptance review recommended DC-01 as a non-OpenCode task that can progress without native Computer Use. Added a server integration regression around the existing persisted-comment/retry API contract.

Evidence:

- New `TestFailedDiffCommentResponseCanRetryWithoutDuplicatingOrResolvingComment` sends a real loopback HTTP comment request to the CreateCode handler with a synthetic run function that fails the first assistant response and completes the second.
- The test waits for the first Run to settle as failed, calls only the saved comment's `/respond` endpoint, and verifies a distinct completed Run, exactly one persisted comment, unchanged unresolved state, and exactly two synthetic run calls.
- The focused test passed with `go test ./cmd/createcode -run '^TestFailedDiffCommentResponseCanRetryWithoutDuplicatingOrResolvingComment$' -count=1 -race`; the focused comment endpoint and duplicate-admission tests also passed together under `-race`.
- The first attempt failed in test setup because an `httptest.NewRequest` (with `RequestURI` set) was passed to `http.DefaultClient`. Replacing it with `http.NewRequest` fixed the test; no product code change was needed for that failure.

Disposition: DC-01 now has backend HTTP integration evidence for saved-comment preservation and response-only retry. The visible UI action, its retry key lifecycle, and native Wails behavior remain unverified; keep the P0 acceptance item open until the UI path is exercised. No OpenCode files or data were accessed.

## Cycle 55: ED-01 native Wails conflict verification

An independent agent recovered its Computer Use runtime and completed the planned UI case in a fresh isolated CreateCode Wails app and synthetic smoke server. The earlier failed `node_repl` setup in the primary session did not prevent continued work through the independent compliant runtime.

Evidence:

- The native UI created a disposable session and first synthetic Run that wrote `example.go` with `original`. The editor was changed through the UI to `local` with Autosave disabled; the editor showed an unsaved state.
- A second prompt containing the test-only marker `[ED-01 synthetic file edit]` ran through the same CreateCode session. The fake runner wrote `remote` to the same file. Saving from the native UI produced a visible merge-conflict block containing both alternatives and explicit `Keep mine`, `Use server`, and `Keep both` choices. Accessibility output confirmed the editor retained both alternatives and entered `Resolve conflicting edits` state.
- A native screenshot was captured and visually inspected in the Computer Use tool output. The Computer Use API did not provide a documented export-to-file method, so this screenshot is not a separate workspace image artifact.
- Smoke server exited with PASS. No real provider or credentials were used. The conflict remained unresolved only in the disposable app; no synthetic workspace save occurred. No OpenCode files or data were accessed.
- A separate red banner, `a temporary workspace can only be used by its owning session`, remained visible despite same-session file tree/editor access. Source points to parent `/changes` or `/diff` error display, but the exact failing request and root cause are still under investigation. Do not merge this observation into ED-01's conflict result.
- A bounded follow-up tried the Diagnostics panel through the native UI. It briefly showed `Recording locally`, then later showed recording off with zero entries; it did not expose a path/status/cwd/session ID for the failing request. The isolated server log included four `api fault status=500 title="git failed"` lines, but no route correlation. A stale session and recovery draft were also visible against a fresh empty server, so this second observation is contaminated by profile/server mismatch and does not identify the original banner cause. No stale draft was opened or discarded.
- The app was closed and the smoke server returned HTTP 204 to its completion endpoint; its harness exited PASS. A uniquely named disposable app profile under the OS Temp directory remains because deletion was rejected by tool policy. The pre-existing QA executable also remains in its build-check directory; no app process is running.

Disposition: ED-01's stated conflict-preservation behavior is verified in the native Wails UI with a synthetic runner; mark the dedicated acceptance row verified for this boundary. The workspace ownership banner remains a separate unresolved native usability defect. Native server-event delivery/replay and OpenCode investigation/migration remain incomplete.

## Cycle 56: TC-01 native lifecycle attempt and CreateCode app discovery

The browser-dev TC-01 result did not establish behavior in the packaged Wails app, so a native fake-run attempt was made with an isolated server.

Evidence:

- The native UI showed a synthetic Run in `Running` state with `Stop current run`, then later Home with one unread completion notice. The harness delay was fixed at 12 seconds; pane-hide/tab-switch actions occurred after completion, so no active-state persistence conclusion can be drawn.
- The harness was re-run with a 90-second synthetic delay and exited PASS, but the corresponding Wails process did not expose a native window to Computer Use. Thus the long-running native scenario was not executed. Active Run persistence, notice-read while active, explicit stop, and reload-after-cancel remain native-unverified.
- OpenCode investigation was not started. The Computer Use inventory returned no candidate app/window. A search limited to the CreateCode workspace found `desktop/desktop.exe`; this is only a candidate launch path, not evidence the actual app was selected or configured. No OpenCode path was searched/read.
- A QA profile was not deleted because the cleanup command was rejected by tool policy. No matching app process or smoke server remained at the end of the bounded attempt.

Disposition: keep TC-01 native acceptance open. Continue by launching the explicitly identified CreateCode executable through the documented Computer Use API and confirming its connection via the UI before any OpenCode operation. No goal state was changed.

## Cycle 57: CreateCode Go suite and desktop connection discovery

The explicit `desktop/desktop.exe` path launched through Computer Use and presented a native CreateCode Settings window. Its configured URL `http://127.0.0.1:8090` had a blank token and returned `Server unavailable or authentication failed`. Changing the UI URL to `http://127.0.0.1:18093` (the listen port of the running `createcode-server` process) with the token left blank returned the same error; the UI URL field was restored to `8090`. No project, session transcript, or OpenCode content was opened.

The concurrent non-UI work completed with `go test ./cmd/createcode -count=1 -timeout=900s` PASS (239.756 s), `go vet ./cmd/createcode` PASS, the full React suite 204/204 PASS, `npm run check` PASS, and focused Diagnostics plus comment retry tests passing under race detection (the new DC-01 failure/retry test also passed five repeats). These are repository-level results, not evidence the unauthenticated desktop is connected to the user's server.

Disposition: continue from a correctly authenticated CreateCode desktop connection before doing any OpenCode inspection or migration. The desktop UI connection is currently unconfirmed; no credential was read or guessed and no OpenCode operation took place. Goal remains active.

## Cycle 58: DC-01 visible retry action regression

DC-01 had HTTP server evidence but no assertion that the user-facing retry control sends only a response retry. Added `DiffReview.test.tsx` to the normal frontend test command.

Evidence:

- The React DOM case loads exactly one saved unresolved comment whose assistant response failed, triggers the explicit `Retry assistant response` control, injects an unknown 503 result, and retries. It verifies the same `Idempotency-Key` is reused, the endpoint is `/comments/1/respond` with `{}` twice, no comment-create POST or resolution PATCH is sent, the comment body stays visible, and it remains unresolved.
- Focused `npx tsx --test src/features/workspace/DiffReview.test.tsx` passed. Full `npm test` passed 205/205, and `npm run check` passed.
- Together with Cycle 54's loopback HTTP test, DC-01 now has separate frontend retry-action and server retry semantics evidence. It is still React DOM + fake server, not native Wails acceptance.

Disposition: mark DC-01 HTTP/React DOM boundaries verified and retain the native Wails gap. No OpenCode files or data were accessed.

## Cycle 59: isolated desktop connection route and module-level verification

The prior desktop settings attempt failed because no token was configured in the UI. The connection path was traced from the desktop README and server entry point without reading or exposing any existing credential.

Evidence:

- `desktop/README.md` documents `CREATECODE_URL` and `CREATECODE_TOKEN` as process-start inputs for the desktop bridge; the server accepts `CREATECODE_SERVE_TOKEN` (or the legacy `CREATECODE_TOKEN`) and `CREATECODE_DB` selects an isolated database. This supports a disposable authenticated CreateCode lab with a synthetic token and private DB, independent of the existing server credential.
- A retry of the prescribed Computer Use initialization still returned `failed to write kernel assets: 指定されたパスが見つかりません。` The app UI therefore was not driven in this cycle. Existing-server token extraction was not pursued.
- `go test ./... -count=1 -timeout=900s` from `desktop/` passed (3.791 s); `go vet ./...` from the same module also passed.
- The earlier broad root command passed `cmd/createcode`, all `internal/*`, and `ui` packages, but its aggregate result was not clean because the repository root has no Go package, `desktop/` is a separate module, and untracked `work/` scratch packages include duplicate entry points and failing terminal experiments. Do not interpret that aggregate failure as a product regression or use it to claim the whole repository is clean.

Disposition: the isolated authenticated launch route is identified but not yet exercised in the UI. OpenCode inspection and migration remain unstarted and must continue only through CreateCode UI. Goal remains active; no existing user server credential or OpenCode data was accessed.

## Cycle 60: live API stream visibility in diagnostics

The diagnostics panel promised to collect API communication and server logs, but source review found a concrete blind spot: API entries were appended only by a deferred handler after the request returned. A long-lived SSE connection therefore remained invisible to the diagnostics panel for its entire active lifetime, exactly when native streaming issues are being investigated.

Change:

- `diagnosticResponseWriter.Flush` now publishes an in-progress API entry using the same request ID as its eventual completed record. Subsequent flushes replace that entry instead of creating duplicates; handler completion replaces it with a final entry.
- The diagnostics panel labels active API entries as streaming, including Japanese UI. Response bytes and the captured body update at flush boundaries; the existing 4 KB capture cap and redaction still apply.
- Added a Go regression that keeps an SSE-like handler open, confirms its entry and bytes are visible before close, then verifies that the same single entry becomes completed. Added a React DOM test for the visible streaming state and final refresh.

Evidence: focused diagnostics Go tests passed under `-race`; the DiagnosticsPanel DOM test passed; `npm run check` passed; full frontend suite passed 206/206; the full `go test ./cmd/createcode -count=1 -timeout=900s` suite passed (188.727 s); `go vet ./cmd/createcode` passed; `npm run build` passed. Vite retains its existing warning that the main bundle exceeds 500 kB. Native Diagnostics UI confirmation is not yet established for this cycle.

Disposition: this improves the debug feature without broadening the OpenCode access path. No OpenCode files or data were accessed. Native Diagnostics UI confirmation remains open; Goal remains active.

## Cycle 61: UI runtime retry and FT-01 fallback attempt

The running user's installed CreateCode launcher was inspected without reading or emitting its credential. It privately retrieves a CurrentUser DPAPI-protected token, supplies the configured `127.0.0.1:18093` URL to the installed client, and checks that the listener belongs to the installed server. The installed `CreateCode.exe` window itself is blocked by the Computer Use product policy, so it was not controlled and no OpenCode content was opened.

The isolated FT-01 path was attempted with the repository-built `desktop/desktop.exe` and existing opt-in smoke harness. The harness completed successfully and returned HTTP 204 to its completion endpoint. After the repo app launched, the first Settings click failed with `coordinate input geometry is unavailable`; a fresh app/window/state observation and one retry returned the same error. Following Computer Use recovery guidance, no further input was sent. FT-01 did not run. The app was not connected to the user server and the isolated server/harness is no longer listening.

Disposition: this is separate from the earlier node_repl kernel-asset failure: the agent's independent `node_repl + @oai/sky` kernel worked, but the current window click geometry failed twice. The safe launcher path is understood, but the installed app automation policy is a hard UI boundary. Continue other work while leaving FT-01 and all OpenCode operations unverified; do not bypass the policy. Goal remains active.

## Cycle 62: GT-01 conflicting branch HTTP safety

The acceptance table still said `API不足`, although the current branch already had a state-bound Git action endpoint and UI confirmation. Verified the missing high-risk case through the full authenticated HTTP handler with a dedicated temporary Git repository:

- The target branch changes the same tracked file that now has a conflicting uncommitted local edit.
- A switch request without confirmation returns HTTP 409 (`confirmation required`) and leaves the current branch and local bytes intact.
- A second request with explicit confirmation attempts the ordinary `git switch`; Git correctly rejects the actual content conflict with HTTP 409. Branch and local bytes remain unchanged, and no stash is created.
- The scenario passed three consecutive times under `-race`. Existing `GitPanel.test.tsx` checks the user review, fresh repository-state check, and editor dirtiness/in-flight-save recheck in React DOM. `go vet ./cmd/createcode` passed.

Disposition: GT-01 backend safety and React DOM review semantics now have direct evidence, but native Wails UI remains unverified. Update the item-level row accordingly. No OpenCode files or data were accessed; the goal remains active.

## Cycle 63: FT-01 native automatic workspace reconciliation

The earlier native FT-01 test required a manual Refresh to see a file change made by a completed Run. That meant an already-open editor could keep showing old bytes while appearing saved. Added a run-transition observer that bumps the workspace version after an observed Run settles, allowing the existing open-file reconciliation to fetch the latest content. It also handles short Runs first observed after completion, while ignoring unrelated or still-queued workspaces.

Evidence:

- Built a fresh Wails executable and connected it to an isolated fake server with a synthetic token. The first UI Run wrote `example.go=original`; the editor opened that file. A second UI Run changed it to `remote` while the same editor tab remained open.
- Without clicking Refresh, after Run state became Completed the editor showed `remote` and `Updated from server`. Accessibility state showed exactly one `Edit · example.go` tab. No active or queued Runs remained; the harness completion endpoint returned HTTP 204.
- Captured and visually reviewed a Computer Use screenshot of the refreshed native editor state. The screenshot is tool evidence and has no exported workspace image path.
- Added focused transition tests for settlement, short completed Runs, queued/unrelated Runs, and server/workspace changes. `npm run check` passed; full `npm test` passed 210/210; `npm run build` passed with the existing large-chunk advisory.

Disposition: FT-01 is verified for the native Wails UI against the isolated fake runner and automatic reconciliation path. This does not verify real provider behavior or any OpenCode inspection/migration. No OpenCode files or data were accessed; the goal remains active.

## Cycle 64: supported server-auth routes and handoff boundary

An independent source-only review examined the CreateCode README, desktop entry point, bridge, and frontend connection form to find another way to reach the user's real server without reading a credential or interacting with OpenCode outside CreateCode.

Evidence:

- The repository documents two supported connection paths: provide `CREATECODE_URL` and `CREATECODE_TOKEN` when starting the desktop app, or enter them in Settings > Connection. The bridge retains the token in process memory and sends it as a Bearer token to CreateCode API endpoints; the frontend does not persist it.
- No repository-supported mechanism transfers a credential from the installed launcher's process to a separate repo-built desktop process. The installed `CreateCode.exe` remains blocked by Computer Use policy. Rebuilding/wrapping the app to evade that boundary is not an acceptable workaround.
- The repo-built Wails application connected only to the isolated synthetic server in this pass. OpenCode content was not accessed.

Disposition: no currently accessible, policy-compliant UI path can authenticate the repo-built app to the existing user server. Continue only by inspecting another already-accessible CreateCode UI surface or by using one of the documented routes when it is allowed. Do not mark the Goal blocked; continue independent verification and implementation work meanwhile.

## Cycle 65: existing browser surface observation attempt

To test whether the already-open local browser might provide an authenticated CreateCode route, Computer Use selected only the browser window returned by its own inventory and attempted a read-only observation. The returned window was minimized; after activating it and refreshing the state, the Computer Use runtime stopped because it could not determine the current browser URL with enough confidence to enforce policy.

Disposition: the browser page and connection state remain unverified; no site content or credentials were read and no page interaction occurred. Do not use direct HTTP/API, browser-storage, or alternate automation to infer the page. Continue the independent native Diagnostics UI check in the isolated synthetic environment.

## Cycle 66: native Diagnostics API-history confirmation

Used a fresh repository-built Wails app, isolated fake server, and synthetic token. From the UI, opened Settings > Diagnostics, enabled local recording, and generated ordinary app requests.

Evidence:

- Diagnostics showed successful `GET` rows for `/api/v1/status`, `/approvals`, `/models`, `/notifications`, `/settings`, `/projects`, and `/sessions`, with HTTP 200, request IDs, and truncation indicated for the models record.
- The native panel showed 28/1000 records and the recording state. A Computer Use screenshot of the diagnostics list was visually reviewed.
- `GET /api/v1/events` appeared once as a `streaming` record with a request ID. Refresh retained the same single record and ID. The isolated harness was then completed with HTTP 204 and its process exited; the UI did not demonstrate the SSE record transitioning to completed after this harness shutdown.

Disposition: native Diagnostics UI and API-history rendering are verified for this isolated setup. The in-flight SSE visibility and deduplication are verified; native SSE completion/reconnection after disconnection is still unverified. This does not collect arbitrary server-side logs outside the app's captured API diagnostics. No real user server, credentials, or OpenCode data were accessed.

Follow-up: a restart test was considered to close the SSE stream, but a fresh read-only check found no listener on the isolated test port 18092 and no matching disposable process. No process was started or restarted; the completion transition remains unverified.

## Cycle 67: standard server-log capture wiring

The isolated native Diagnostics screen showed an API 400 and request ID for a harmless failed file read, but no server-kind record. Source inspection established that this test harness starts `newTestServer` directly and therefore skips the production `serveCmd` call that routes Go standard-log output to stderr and the diagnostics buffer. This screen result cannot establish a production logging failure.

Change and evidence:

- Extracted `diagnosticLogOutput(stderr, diag)` and routed the production server logger through it.
- Added a regression that writes a standard Go log entry through this same production output helper, confirms the original line still reaches stderr, confirms a `server` diagnostics entry is created, and verifies token redaction.
- Focused tests passed under `-race`: `TestStandardServerLoggerWritesRedactedEntryToDiagnostics` and `TestDiagnosticServerLogsRedactTokensAndCookies`. `go vet ./cmd/createcode`, `gofmt`, and `git diff --check` passed.

Disposition: server-log capture wiring and redaction have unit evidence. Native UI display of a production-server log line remains unverified because the UI harness bypasses `serveCmd`; do not classify that harness outcome as a product defect. No OpenCode data was accessed.

## Cycle 68: production-server UI harness launch boundary

An independent agent confirmed the supported isolated launch inputs from source (`serve --addr HOST:PORT`; `CREATECODE_SERVE_TOKEN`, `CREATECODE_DB`, and `CREATECODE_USER_CONFIG`) and built a disposable server executable. Launching that long-lived server with the tool's `Start-Process` was explicitly rejected by execution policy. A read-only listener check found no process on the proposed port 18113, so the Wails UI was not connected to it.

Disposition: do not switch to another process-launch mechanism to bypass the denial. The production logging path is source- and unit-tested, while its native UI row remains unverified. No user server, credentials, or OpenCode data were involved.

## Cycle 70: current CreateCode UI connection state

After the prior harnesses exited, a current read-only check found the installed CreateCode process and the repository-built desktop process. The installed app remains unavailable to Computer Use. The repository-built window was selected through the independent `@oai/sky` runtime and visually inspected without opening accessibility details, clicking, or reading credentials.

Evidence: the exact owner was `C:\src\createcode-autonomy\desktop\desktop.exe`, window title `CreateCode`; its UI showed `server unavailable` in the connection banner and Home. The existing user server still listened on `127.0.0.1:18093`. No token, project, session, or OpenCode content was read.

Disposition: the accessible repo-built UI is not authenticated to the existing server; the installed launcher path remains policy-blocked. No data migration can be claimed. Continue independent P0 verification; the goal remains active.

## Cycle 71: native connected Run/notice lifecycle and XF-01 boundary

The TC-01 native smoke run also produced connected UI changes: Run C completed and created an unread notice; Runs D and E appeared as `Running` and later completed naturally with notifications. These observations add native evidence that the visible Run/notice state changes while the isolated app is connected.

Disposition: this does not prove native `Last-Event-ID` recovery or duplicate suppression after an injected SSE interruption. Browser E2E and bridge unit/race evidence remain the direct evidence for replay semantics. Keep XF-01 partial; no production server or OpenCode content was accessed.

## Cycle 72: native SSE replay fixture

The existing native smoke harness could not interrupt only the active events stream while preserving the server and event history. Added test-only controls to its local mux: pause/resume event-history GETs, cancel active SSE request contexts while rejecting reconnects, resume SSE requests, and inspect received `Last-Event-ID` values and active stream count. All control endpoints require the harness's synthetic bearer token; no production route or runtime behavior was changed.

Added `TestSmokeEventControlInterruptsSSEAndHoldsHistory` to verify that the fixture closes an active stream, keeps reconnects paused, resumes with the received cursor, and releases held history requests. `go test ./cmd/createcode -run '^TestSmokeEventControlInterruptsSSEAndHoldsHistory$' -count=1 -race` passed.

Disposition: this enables the next native Wails XF-01 test; it is fixture evidence only and does not yet prove native UI event replay/deduplication. No real server, credentials, or OpenCode data were accessed.

## Cycle 73: avoid cross-test SSE contamination

The first native XF-01 setup connected to port 18092 and reported three active SSE streams with overlapping cursors. Process inventory showed multiple task-created temporary Wails binaries, so the active streams could not be attributed to the new window. No stream was interrupted and no older window was manipulated. The fresh UI had reached `Server connected`, `Live updates connected`, and a baseline Run `Running` with `Run accepted`.

The isolated smoke harness was completed through its token-guarded test control; it returned HTTP 204 and the Go test exited PASS (274.950 s). A current listener check confirms 18092 is no longer listening. Added optional `CREATECODE_UI_SMOKE_ADDR` so the next native test can use a fresh port and avoid older temporary app instances.

Disposition: XF-01 replay remains unverified; do not attribute old streams to the fresh UI. The next attempt uses 127.0.0.1:18113 and will stop before interrupting if more than one client stream appears.

## Cycle 74: XF-01 native SSE replay and UI deduplication

Reran the Wails scenario on fresh loopback port 18113 with one isolated repo-built app and the synthetic smoke harness. Confirmed the listener PID belonged to the opt-in Go test process; the event control snapshot showed exactly one active native stream before interruption.

Evidence:

- A baseline Run in the native UI created session history IDs 1 (`prompt`), 2 (`token`), and 3 (`notice`). The stream was interrupted while history requests were held. Reconnect attempts carried `Last-Event-ID: 3` and no active stream was accepted while paused.
- Through the CreateCode UI, started a separate delayed Run and clicked `Stop current run`. While events and history were paused, the UI displayed the Run cancellation result but not the cancellation activity row. This produced the separate prompt event ID 4 and cancel event ID 5 for Run `run_7940763361b7f6dc`.
- Resumed SSE while history remained held; the cancellation activity appeared in the Wails UI. After resuming history, the durable event history contained one cancel record with ID 5, and the accessibility tree still contained exactly one `Run cancellation requested` row.
- Captured and visually reviewed the final native screenshot. The harness completion control returned HTTP 204, `TestDesktopBrowserHarness` passed (254.51 s), and a listener check confirmed port 18113 stopped.

Disposition: XF-01 native replay and visible cancellation-row deduplication are verified for this isolated Wails/fake-run scenario, alongside existing browser E2E and bridge unit evidence. This does not establish production-server behavior or access to OpenCode data. No existing app window, user server, credential, or OpenCode file was touched.

## Cycle 75: real server endpoint found; auth still unavailable in repo-built UI

An independent read-only process/listener inventory confirmed the existing installed `createcode-server.exe` (PID 20592) is listening on `127.0.0.1:18093`. The repo-built desktop UI had retained the prior synthetic harness URL `127.0.0.1:18092`. Through CreateCode Settings, changed the server URL to `http://127.0.0.1:18093` and attempted connection with the token field empty; the UI returned `Server unavailable or authentication failed`.

Source evidence: `desktop/bridge.go` checks `/api/v1/version`; `cmd/createcode/serve.go` requires bearer auth on all endpoints including health. The UI/bridge collapses transport errors and non-200 responses into the same message, so this UI result alone cannot distinguish the exact cause. Given the empty token and server auth requirement, missing auth is the concrete likely cause; no credential was read or entered. The Settings dialog remains open with URL `http://127.0.0.1:18093` and an empty token field.

Disposition: no OpenCode files, sessions, logs, or configuration were opened; migration remains unstarted. The user’s existing server and installed CreateCode process were not restarted or altered. Resume only via CreateCode UI after a valid token is supplied through its Connection settings; the first acceptance check is that Settings reports a successful connection and the status changes to connected. Consider a code fix so the bridge exposes a safe error class (auth vs transport) instead of the current ambiguous message.

## Cycle 76: connection diagnostics distinguish auth from transport

Updated the desktop bridge connection check to return a bounded error code for authentication required (401/403), server unavailable (transport failure), and unexpected HTTP status. The response includes status only for HTTP responses; it never forwards upstream bodies or credentials. Startup now maps authentication failures to the existing `auth-error` UI state. Added Go coverage for 401, 302, 503, and unreachable-server outcomes. Focused Desktop Go tests passed and `npm run check` passed.

Boundary: this repo-built window was not rebuilt/restarted to visually verify the changed message. The real server connection still needs a valid token entered in CreateCode Settings; no credential was read or entered. The migration and OpenCode inspection remain unstarted.

## Cycle 77: native UI confirms the real connection failure is authentication

Built a fresh temporary Wails executable from the modified frontend and desktop module. In its CreateCode Connection settings, entered the existing server URL `http://127.0.0.1:18093` and left Access token empty. The UI returned `Authentication required`; this is a visible response from the real listening server and confirms the earlier generic failure was authentication, not server downtime. The URL and empty token are visible in the captured Computer Use screenshot.

Verification after the source change: `go test ./... -count=1` in `desktop/` passed; frontend `npm test -- --run` passed 210/210; `npm run check` passed; `npm run build` passed with the existing large-chunk advisory; and `go build` produced the isolated temporary Wails app successfully. The visual check was on that fresh repo-built Wails app, not the installed launcher. No token was read or entered and no OpenCode file, setting, session, or log was accessed.

Disposition: the remaining connection prerequisite is a valid server token supplied through CreateCode Settings. Migration remains unstarted; keep the goal active and continue unrelated verification while authentication is unavailable.

## Cycle 78: repository-wide Go and frontend regression pass

Re-ran broad checks against the current dirty worktree: `go test ./cmd/createcode -count=1 -timeout=900s` passed (238.301s); `go test ./internal/... -count=1 -timeout=900s` passed for all internal packages; Desktop `go test ./... -count=1` passed (3.865s); frontend `npm test -- --run` passed 210/210; `npm run check`, `npm run build`, and Desktop `go build` passed. `go vet ./cmd/createcode` and Desktop `go vet ./...` passed. The build retains Vite's existing advisory for a JavaScript chunk slightly over 500 kB.

Disposition: this is broad code/test/build evidence for the current tree, not proof that every product surface is correct in the installed application. The native auth-classification screen is separately verified in Cycle 77. OpenCode UI inspection and migration are still unstarted because the real CreateCode server requires a token that is not available in the repo-built UI; no token or OpenCode data was read.

## Cycle 79: DC-01 native comment retry

Extended only the opt-in synthetic Wails smoke fixture with one tracked review file, a pre-seeded session, and a fake-run behavior that fails the first diff-comment response and completes the next. Connected the temporary repo-built CreateCode UI to fresh loopback port 18114 with the fixture-only bearer token. In the UI, opened the seeded session, viewed `review.go` in Diff, created one line comment, observed the first assistant response fail, then clicked `Retry assistant response`.

Evidence: native UI showed two Runs (one failed, one completed) and one saved comment still `Unresolved`; an independent GET of the synthetic comments endpoint returned exactly comment ID 1 with `resolved=false` and `response_state=completed`; the synthetic run ledger returned one failed and one completed Run for that session. The completion control returned HTTP 204 and `TestDesktopBrowserHarness` passed (148.345s). Listener 18114 and the temporary desktop/test processes exited afterward. Acceptance row DC-01 now records native Wails coverage.

Disposition: DC-01 is verified through backend HTTP, React DOM, and native Wails on a synthetic provider-free scenario. This does not access or migrate OpenCode data. The real-server authentication requirement remains unresolved; no real credential was read.

## Cycle 69: TC-01 native Run lifetime under tab, pane, and notice actions

The earlier native attempt lacked time margin: Run B reached its natural three-minute completion at the same boundary as the notice-read action. It was treated as inconclusive and repeated with two overlapping Runs in a fresh isolated Wails smoke harness.

Evidence:

- Run C completed in the fake executor and created one unread notice. Run D began later in a separate session. Closing D's editor tab and hiding the workspace pane while it was active left its sidebar status at `Running`.
- A definitive repeat used Run E (`ses_f6bf55d255f5f9b9`). While E was active, its tab was closed, the workspace pane was hidden, and D's separate completion notice was marked read. The UI showed 0 unread immediately after the action and still showed E `Running` after 90 seconds.
- Captured and visually reviewed a native screenshot and accessibility tree at the 90-second check. No stop or replay occurred. The isolated harness completion endpoint returned HTTP 204; Go test exited PASS (`1153.235s`).

Disposition: TC-01 is verified in native Wails UI for the isolated fake-run boundary. The acceptance row notes that the run/notice endpoint state was not independently read after the 90-second UI observation. No production server, credentials, provider, or OpenCode data were involved.

## Cycle 80: alternate server-auth recovery path and independent Git checks

Source review confirmed the installed server process on loopback port 18093 is `createcode-server.exe` under the user's CreateCode Desktop directory (PID 20592; process start 2026-10-27). Its parent chain is a Codex-launched PowerShell process. I did not inspect its command line, process environment, memory, credentials, or database contents. The repo server implementation requires a startup bearer token from `CREATECODE_SERVE_TOKEN` (fallback `CREATECODE_TOKEN`), seeds that token as admin in SQLite, and exposes no API-token issue/rotate route. The desktop connection settings accept a user-supplied token; there is no supported token readback path.

Safe alternative identified: rotate auth by restarting the existing server with a newly generated process-scoped token, then enter that token in CreateCode Settings. This is not safe to execute yet because the current process's DB override, working directory, inherited provider settings, and launch contract are not verified; guessing could start against a different database or break the active service. No existing token was recovered or changed. A real CreateCode screen action was not attempted in this pass because the required Computer Use `node_repl` kernel failed twice with `failed to write kernel assets: 指定されたパスが見つかりません` (including after reset).

Independent P0 progress: `go test ./cmd/createcode -run '^TestGitHTTPSwitchConflictRequiresReviewAndNeverDiscardsChanges$' -count=1 -timeout=120s` passed (7.309s), and the full frontend suite passed 210/210 (86.98s). The test covers refusal before confirmation and after explicit review when Git detects conflict, preserving the current branch and local file without stashing. This remains backend/React evidence; native Wails GT-01 is still unverified.

Disposition: keep the main migration Goal active. Real OpenCode inspection and migration remain unstarted. Next safe route is to identify the server's supported launcher/config contract without reading secrets, then rotate to a new token only if the existing database and required process environment can be preserved. If that cannot be established, continue with isolated product acceptance work and report the exact handoff requirement rather than guessing.

## Cycle 81: offline desktop diagnostics for connection failures

Reviewing the existing Diagnostics path exposed a gap: the panel could only mount after a server connection, and its records came from an authenticated server endpoint. Therefore an auth or transport failure could make the very diagnostics needed to investigate it unavailable. The desktop bridge now keeps a temporary, bounded local ring of connection attempts and failed API calls. Entries contain method, query-free API path, HTTP status, byte counts, duration, request ID, and a fixed failure category; they omit token, headers, request/response bodies, and server URL. The Settings panel is available while disconnected, labels desktop/server evidence separately, combines the newest 1,000 entries, and still shows richer redacted server API bodies and Go application logs when the server can be reached.

Regression evidence: a synthetic unauthorized server produced a readable 401 `authentication_required` record while the local diagnostics endpoint remained available; synthetic 500 responses confirmed body, query, and server URL were absent; the ring cap and re-enable clearing were checked. `go test -race . -count=1` passed in `desktop/` (4.173s), full frontend tests passed 211/211, focused DiagnosticsPanel tests passed 2/2, `npm run check`, `npm run build`, Desktop `go vet ./...`, and a Windows Wails executable build passed. Vite retains its existing >500 kB bundle advisory. Native Wails verification of the new disconnected state was not performed this cycle because the required Computer Use `node_repl` runtime failed to initialize twice, including after reset; the prior connected Diagnostics screen evidence remains in Cycle 66.

Alternate migration finding: the live server process was rechecked on `127.0.0.1:18093` (PID 20592), and `go version -m` identified its binary as the same repository revision as the current checkout (`1debdf8`, built dirty). A stale-version mismatch is therefore not supported by the available evidence. The missing valid bearer remains the confirmed connection blocker. No command line, process environment, memory, credential, database, or OpenCode data was inspected; no server restart or OpenCode operation occurred.

Disposition: this removes one debugging blind spot and provides a safer diagnostic path for the next CreateCode connection attempt. It does not prove all application behavior or satisfy migration. OpenCode inspection/migration remains unstarted; Goal stays active. Native Wails confirmation of offline diagnostics and a safe, same-database token rotation path remain open.

## Cycle 82: connected browser route found; auth workaround and path-scope problem

Computer Use inspection of the existing CreateCode browser tab at `http://127.0.0.1:5183/` showed the app status `サーバーに接続済み` and the existing OpenCode task. That task's prior Run was visibly `失敗 exceeded 25 tool steps`; there was no active Run and the UI said retry availability was not provided. This is an alternate reachable CreateCode UI route, so the desktop Settings token failure is not by itself a universal CreateCode connection blocker.

A bounded read-only status Run was submitted through that existing CreateCode task. The task had no associated project; the project selector only showed `C:\Users\dev` and `C:\Users\dev\AppData\Local\Temp\cc-smoke`, not `C:\src\opencode`. The run began with Bash path probes and prompted for approval repeatedly. I selected “always allow this tool for this project” twice, and further prompts in that same Run continued. Source review later showed that each Run snapshots policy once at startup, so same-Run prompts do not indicate that the saved rule failed. The model then proposed a scan of `C:\Users` outside the named target. That request was denied and the Run was stopped. A pending command to inspect `log_tail.txt` and `probe.txt` in its current task workspace was also denied because it was outside the permitted target root. The run is visibly interrupted and requires result review.

No OpenCode files, logs, settings, or databases were read or changed. No migration, app launch, server restart, or credential handling occurred. The status probe's intermediate command outputs were not available in the UI, so target path reachability and prior partial changes remain unknown. Do not replay the failed Run or infer that the target is clean. Next safe UI-only route: continue with the task-session Bash permission, use Windows `cmd` syntax, and verify the command result through the CreateCode UI before proceeding. Project association would help file-panel access, but the shell can address the target by absolute path. If the UI does not surface command output, stop before target edits and continue independent acceptance work.

### Cycle 82 addendum: runner and permission scope verified

CreateCode source confirms the Windows Bash tool is implemented with `exec.CommandContext(ctx, "cmd", "/C", command)` (`internal/tool/bash.go`), and `runAsync` loads `.createcode/permissions` once when each Run starts. The UI's “always allow this tool for this project” action writes `allow=bash` under that session's `CWD` (`cmd/createcode/serve.go`, `internal/approval/writer.go`). Therefore the repeat approvals inside the same Run were consistent with a policy snapshot; they did not show that persistence failed. After selecting that option, a new, narrowly scoped read-only Run completed without any new approval event, consistent with Bash permission being saved for this temporary session workspace. This is scoped to the task workspace, not a global user permission.

The completed Run's visible activity showed only `status=completed` and a run ID; the command output was not exposed in the visible UI/AX state, so target reachability and directory contents remain unverified. I opened CreateCode's own Shell panel and saw that its shell is server-managed and started in the temporary session workspace. The UI terminal interaction did not yield a trustworthy command result; I stopped that shell. No file write, migration, OpenCode launch, or restart was issued. The file tree showed `probe.txt` containing only `probe`; `log_tail.txt` was not opened because it is outside the requested OpenCode target.

Revised next step: continue in the already connected CreateCode browser task, keep its session-scoped Bash permission, and use a short Windows `cmd` command through the agent or Shell only after the UI can surface the command result. The target remains uninspected; do not treat the completed status-only Run as path verification. A CreateCode project association for the target would help file-panel access, but is not required for the shell's absolute-path command path.

## Cycle 83: diagnostic empty-state regression and live browser verification

The isolated CreateCode browser-dev UI was brought up on `127.0.0.1:5183` with a fresh temporary database and user-config directory. Opening Settings > Diagnostics in the live UI reproduced `entries is not iterable` when the local diagnostic ring was empty. The bridge serialized its nil Go slice as JSON `null`, while the frontend spread it as an array. The bridge now emits an empty JSON array, and the frontend normalizes null/missing entries at the API boundary. New Go and React regressions cover both paths.

Evidence:

- `go test ./cmd/createcode -run '^TestDiagnostic' -count=1` passed, as did the diagnostic tests under `-race`.
- Desktop bridge diagnostics tests passed under `-race`; the full Desktop Go suite passed.
- The DiagnosticsPanel suite passed 3/3, including the new null-buffer case; full frontend tests passed 211/211 and `pnpm exec tsc --noEmit` passed.
- Root product packages completed successfully during `go test -p 1 ./...`, but the wildcard also included ignored scratch directory `work/ui-home-20261023`: several old duplicate `main` files made that package fail to compile, and its copied ConPTY diagnostic tests failed to detect the prompt. The product `internal/terminal` package passed. Root `go vet ./cmd/createcode ./internal/... ./ui`, Desktop `go vet ./...`, frontend production build, and `git diff --check` passed. Vite retains its >500 kB chunk advisory.
- In the corrected browser-dev UI, diagnostics could be enabled while connected and showed server recording active with 16 server-side Home API entries after refresh. This was a browser-dev fixture with a temporary DB, not the native Wails app. The download action and native Wails acceptance were not exercised.
- This turn used only the browser CUA path; the separate full-screen `@oai/sky` path was not started. No OpenCode files or processes were touched, and the earlier interrupted OpenCode Run remains unverified and was not replayed.

Disposition: the empty-state defect is fixed and verified in code plus the browser-dev UI. This does not verify every CreateCode feature or satisfy the OpenCode migration objective. Continue the feature acceptance audit, then resume OpenCode work only through the connected CreateCode UI and inspect any unresolved Run before deciding whether a retry is safe.

## Cycle 84: mode safety and user-facing mode guidance

The mode review found that Ask, Plan, and Architect used `ReadOnlyRegistryWith`, which appended configured HTTP tools even though their side effects were unclassified. The mode contract therefore was not read-only for arbitrary configured integrations. These modes now use the curated read-only registry; Build continues to receive configured tools. Regression coverage checks that unclassified tools and mutators are absent from read-only modes while `update_plan` remains available.

The composer now uses short, localized mode names and a live description below the selector. Ask, Plan, and Architect explain that project files are not changed; Build explains automatic project edits and possible approval for other tools. The same help is available in new-task and existing-session composers, and `aria-describedby` links it to each selector. This clarifies the consequential permission difference without changing execution or approval behavior.

Evidence: `go test ./internal/core ./internal/agent ./internal/tool ./internal/approval -count=1` passed; the full frontend suite passed 215/215; `pnpm exec tsc --noEmit` passed; `pnpm build` passed with the existing 518 kB main-chunk advisory; `git diff --check` passed. The mode UI behavior was verified with the isolated React DOM app and mocked API. This does not establish the connected packaged Wails/server/provider behavior.

The repo-built native Wails app was also opened through Computer Use while disconnected. Settings > Diagnostics could be enabled and disabled; the desktop ring retained one `PUT /api/v1/diagnostics` transport-failure record. The installed CreateCode executable launch was rejected by Computer Use product policy; no alternate route was used to bypass that restriction. No OpenCode files or processes were inspected or changed. The earlier interrupted OpenCode Run remains unverified and was not replayed.

Disposition: mode registry safety and both composer explanations have automated regression evidence, and offline desktop capture was observed in the local repo build. OpenCode diagnosis and migration remain incomplete and must continue through CreateCode UI only. For subsequent UI verification, use the Codex in-app site during investigation and reserve full-screen Computer Use for the final check, per the user's latest instruction.

## Cycle 85: Codex in-app browser verification boundary

Per the user's latest direction, ordinary UI checks and screenshots use the Codex in-app browser; full-screen Computer Use is reserved for the final check. Only one Computer Use route is used at a time. This operation rule was added to the existing Notion CreateCode procedure page.

The repo's documented browser verification route was started once at `127.0.0.1:9147` with `go run . -browser-dev`. In the Codex in-app browser, Settings showed server URL `http://127.0.0.1:18092` with an empty token. The UI's Connect server action reported `Server unavailable`. A read-only listener check showed only the browser Bridge on port 9147 among the checked CreateCode ports (8090, 9147, 18092, 18093, 5173, 5183); no API server was listening.

The New task view rendered but its prompt, execution mode, model, effort, and Start task controls were disabled with explanatory text requiring server connection. Settings > Diagnostics could still enable desktop recording while disconnected. The UI showed `Desktop recording on · 1 / 1000 · Server capture unavailable` and one redacted `PUT /api/v1/diagnostics` transport-failure row. This is evidence that local capture works while the configured upstream is unavailable; it is not a connected server-log test. A screenshot was captured and visually reviewed in the Codex in-app browser.

No OpenCode files, processes, APIs, or credentials were inspected or changed. No task was submitted, no unknown Run was replayed, and full-screen Computer Use was not used. The OpenCode inspection and migration remain incomplete; the browser-visible connection blocker is the unavailable API server at the saved URL, with authentication also still unverified because no token is present. Continue with independent CreateCode acceptance work while preserving the no-replay rule and use CreateCode UI only for any later OpenCode investigation.

## Cycle 86: Section and Task labels; nested sidebar disclosures

The user clarified the product terms: a Section is a conversation; a Task is a small TODO-like piece of work. The New task action was renamed New section across the sidebar, tab strip, Home actions, and recovery messages. Task labels remain on the task-progress UI and prompt action. The same-path project/working-folder duplication observed in the current in-app browser was removed from the sidebar tree: when both identify the same directory, the conversation rows appear under one node.

The sidebar uses independently toggleable native disclosures for projects and nested working folders. Chevron state matches the user's reference: right-facing when collapsed, down-facing when expanded. `npm run build` in `desktop/frontend` passed, including TypeScript compilation; Vite retained the existing >500 kB chunk advisory. No test suite was run. The browser tab displayed the pre-build UI and was not reloaded after the build, so browser interaction for these new labels/chevrons is not yet verified. Product acceptance remains open.

No OpenCode files, processes, APIs, or credentials were inspected or changed. No OpenCode Run was submitted or replayed; the overall migration goal remains incomplete.

## Cycle 87: disconnect transition stops diagnostic polling flood

In the Codex in-app browser at `127.0.0.1:9147`, Settings > Diagnostics showed desktop recording enabled with 748/1000 entries and server capture unavailable. The visible recent rows contained repeated transport failures for `/api/v1/status` and `/api/v1/approvals` at roughly ten-second intervals across the displayed time range. This is direct UI evidence for the local bounded diagnostic ring; no request bodies or server-side logs were read.

Source review found that a complete API transport outage set `apiState` to `offline` but left `conn.connected` true. The 10-second Run-state poll, 30-second full refresh, and connection-scoped event effect were gated on `conn.connected`, so they continued after the API became unreachable. Updated `refresh` to treat a fully offline or authentication-failed API as a connection loss, advance the connection epoch to invalidate stale work, and transition the connection state to disconnected. Partial route failures remain distinct and do not disconnect the server.

Added an App-level regression that starts connected, injects total transport failure, verifies the disconnected UI state, confirms both periodic timers are cleared, and checks that periodic API requests stop accumulating. Evidence: `npm test` passed 217/217; `npm run check` passed; `npm run build` passed. Vite retains the existing 522 kB main-chunk advisory. The live 748-entry buffer was not cleared and the browser tab was not reloaded against the new build; runtime behavior beyond React DOM coverage remains unverified.

No OpenCode files, processes, APIs, or credentials were accessed or changed. The OpenCode inspection, root-cause analysis, V1-to-V2 migration, and V1 data transfer remain incomplete; the Goal stays active.

## Cycle 88: Home project registration and diagnostics workflow acceptance

Validated the existing Home “Add project” change and added its dialog test to the standard frontend test command. The flow checks the entered folder through the filesystem API before registering it, retains the dialog and error on failure, and opens the registered project after refresh. Evidence: the frontend suite passed 218/218 before the diagnostics workflow regression was added; TypeScript and production build passed; `git diff --check` passed. Commit: `815076d` (`feat: add projects from home dashboard`).

Added one DiagnosticsPanel workflow regression covering local/server capture enablement, offline local error metadata, server reconnection, combined API and Go-log rendering, JSON download, and stopping both capture buffers. The test uses a mocked bridge/server contract; it is not a packaged Wails or live-server run. The implementation forwards Go standard-library logger output through the redacting diagnostics writer, and source search found the server runtime's `log.Printf` calls use that logger; CLI `fmt` output is outside this capture. Existing Go tests cover request/response redaction and standard-log capture. Evidence: DiagnosticsPanel 4/4, `go test -race ./cmd/createcode -run '^TestDiagnostic|^TestStandardServerLogger' -count=1`, desktop bridge `go test -race . -count=1`, frontend suite 219/219, production build, and `git diff --check` passed. Vite retains its existing >500 kB main-chunk advisory. Commit: `aa10cb0` (`test: cover combined diagnostics capture workflow`).

Two previously untracked CI JSON files were validated as historical reports for `c804941` (`dirty: true`): one records a gofmt failure, and the later report records gofmt/build/vet/test/race success. They are retained as history and are not current HEAD verification. Commit: `633e220` (`docs: preserve historical CI reports for c804941`).

No live browser or packaged Wails check was performed in this cycle. No OpenCode files, processes, APIs, or credentials were accessed or changed. OpenCode diagnosis and migration remain incomplete; the current Goal API returned no active-goal record during this cycle.
