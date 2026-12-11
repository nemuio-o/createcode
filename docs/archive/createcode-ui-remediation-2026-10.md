# CreateCode Desktop UI remediation record

## S0 baseline

| Field | Recorded value |
|---|---|
| Repository | `https://github.com/nemuio-o/createcode` |
| Branch | `review/createcode-current` |
| Baseline SHA | `0025109123e694df6afa0d84d694c33424c02b0a` |
| Start status | No tracked or staged changes; preserve untracked `docs/createcode-session-log-2026-10.md` |
| Scope | S0 and S1 only |
| Test data | Isolated frontend unit fixtures; no production session DB, Git worktree, Shell, or AI task is used |
| Source of requirements | `CREATECODE_UI_REMEDIATION_SPEC.md`, `CREATECODE_136_FEATURE_TRACKING.md`, and `CREATECODE_AI_IMPLEMENTATION_PROMPT.md` from the user-provided package |

The 53-row acceptance table remains in `docs/createcode-ui-acceptance-2026-10.md`. The original 136-row backend status is preserved in `docs/archive/createcode-trace-136.csv`; Desktop implementation, API connection, and behavior verification are tracked in the added columns there. Neither source status implies Desktop completion.

## 2026-10-17 additional review evidence

- Frontend commands: `npm ci`, `npm test`, `npm run check`, `npm run build` — passed. The expanded suite reports 12 tests passed.
- Go commands: root and `desktop/` each passed `go test -count=1 ./...`, `go vet ./...`, and `go build ./...`.
- Red-before-fix: the new typed save-policy regression failed because the policy export did not exist; the React remount regression failed because the shared notice component did not exist. Both pass after their implementations.
- API failure injection: the frontend bridge adapter was mocked to return 401, 403, 503, and a transport disconnect; a subsequent successful response restored the API classification. This does not verify EventSource or the Workspace UI.
- React remount: `ShellDeliveryNotice` and the same input-blocking hook used by ShellPanel were mounted in a real DOM, unmounted, and mounted again. The warning and disabled input remained, terminal A state did not show on B, explicit acknowledgement removed the warning and unlocked input, and the warning distinguished queued input discarded from input whose delivery is unknown. An unavailable terminal remains marked unresolved without a resume action.
- Browser UI: the requested end-to-end save, Shell, Git branch, AI task, API-offline and auth screens were not operated in this pass. Windows WebView was not tested.
- UI-021 research: Microsoft documents current-user DPAPI protection with a keyed integrity check, while machine scope permits any local user to decrypt. DPAPI is technically available, but encrypted atomic storage, file ACLs, retention limits, identity binding, corruption behavior, merge-on-restore and deletion were not built or tested; UI-021 remains unresolved.

## Self-review: why the previous tests missed these regressions

- The previous Shell test exercised the standalone module ledger and queue helpers. It did not mount a React consumer, so it could not detect that ShellPanel's local error state vanished while the ledger lock survived. The new DOM test crosses a real unmount/remount boundary and checks the notice, input lock, terminal isolation and explicit unlock.
- The previous autosave effect selected rows by exact display strings. Its tests covered text merging and queue helpers, not the error string after an error message had been appended. The new save-state policy tests exercise the retry decision independently from presentation text and verify bounded retries, manual save after the cap, status classification and new edits during a failing save.
- The previous API/UI checks did not inject transport and authorization failures. New frontend bridge tests inject network loss, 401/403, 503, recovery, missing-file 404 and ETag conflict 409/412. They still do not test the actual EventSource or browser UI, so those cases remain open.

## S1 issue ledger

| Issue | Root cause confirmed in baseline code | Reproduction / pre-fix evidence | Change | Desktop implementation | API connection | Behavior verification |
|---|---|---|---|---|---|---|
| UI-016 | Confirmed: component body survived anchor changes | Pre-fix source showed one `body` state independent of line/session; static review | Clear text when file/line/revision changes; remount by server/session | Implemented | Existing comments API retained | Browser/session-switch test not run |
| UI-017 | Confirmed: messages cleared in an effect after session render | Pre-fix source inspection; no React test harness | Gate visible messages on server/session key | Implemented | Existing message/history API retained | Browser frame test not run |
| UI-019 | Confirmed: save retry matched the whole displayed error string, while actual status included details; save response could mark Saved without a returned ETag | New typed-state test failed before the classifier/auto-save policy existed | Save state is now typed and separate from display text. Transient errors retry at most 3 times; 401/403, 404, 409/412, and other rejections have separate states. Every attempt rereads body+ETag and merges; a reread matching intended content confirms an unknown prior PUT without rewriting. New edits reset the retry count. Reconnect uses remaining attempts; exhausting the limit pauses automation but leaves manual save enabled. A newer in-flight edit remains dirty. | Partial | Existing ETag/If-Match API retained | Pre-fix missing-policy failure and post-fix policy tests pass; bridge network/401/403/503 plus recovery injection pass. Workspace save/AI conflict browser flow not run |
| UI-020 | Confirmed: refresh used connection epoch only | Pre-fix source inspection | Add monotonically increasing refresh sequence; ignore stale results | Implemented | No API change | Out-of-order server fixture test not run |
| UI-021 | Confirmed: file drafts live in component memory and layout storage excludes contents | Source inspection | No plaintext crash-recovery storage added because no verified OS-protected storage boundary and restart/merge validation exist | Unresolved | No API change | Restart recovery not run; S1 gate remains blocked |
| UI-022 | Confirmed: failed re-read left old buffer saveable and unlabeled | Pre-fix source inspection | 404 marks file missing, preserves draft, makes editor read-only and disables save; clear missing on successful re-read | Implemented | Existing filesystem API used | Branch-switch browser test not run |
| UI-024 | Confirmed: unknown-delivery state and local error text lived inside ShellPanel and disappeared on unmount | Red-before-fix React DOM test failed before the shared notice module existed | React notice subscribes to the scoped process-lifetime ledger and survives actual DOM unmount/remount. It distinguishes possibly executed input from discarded queued input, directs the user to inspect visible terminal output, and requires explicit acknowledgment. ShellPanel uses the same subscription to keep xterm and form input disabled. If a terminal disappears, a terminal-specific unresolved warning remains and cannot be acknowledged without inspecting that terminal. The notice states the app-restart limitation. | Partial | Existing terminal API retained | React DOM unmount/remount, A/B isolation, acknowledgement, queue-discard distinction and unavailable-terminal tests pass; full ShellPanel/xterm/network scenario not run; app restart drops the lock |
| UI-025 | Confirmed: queued raw input had no target-aware cancellation | Pre-fix source inspection | Bound queue items to server/workspace/session/terminal and discard unsent items on target change | Implemented | Existing terminal input API retained | Real terminal switch test not run |
| UI-033 | Partial: SSE reconnect indicator existed while API reachability/auth were not classified | Source inspection | API refresh distinguishes checking, offline, 401/403 auth errors, and SSE reconnect independently; workspace actions pause unless API state is online; stale EventSource callbacks are epoch-guarded; recovery refreshes server state | Partial | Existing APIs and refresh/resync polling retained | Injected bridge network/401/403/503 and recovery tests pass; actual EventSource disconnect/recovery and browser UI are untested |
| UI-034 | Confirmed: composer draft used session ID alone | Pre-fix source was detected by failing `safety.test.ts` | Use serialized server URL + session ID as draft key | Implemented | No API change | Cross-server UI fixture not run |
| UI-035 | Confirmed: creation callback returned only ID and `openSession` read stale `sessions` closure | Pre-fix source inspection | Pass created cwd directly to session activation | Implemented | Existing create response contract unchanged | Creation flow browser test not run |
| UI-036 | Confirmed: raw input queue had no capacity limit | Pre-fix source inspection | Add 128-item cap and reject more input with visible status | Implemented | No API change | Slow-network real terminal test not run |

## S1 tests and gate

Required cases: SAFE-01–07, XF-01/03/04/05/06, ED-01/02/03, SH-01/02/03/05/06–11, GT-02/07, and TC-01. Each row is marked only from an executed test or browser/Windows observation; unexecuted cases remain open. S1 is complete only when the required safety cases pass and the S1 issues have evidence for their applicable layers.

| Case | Result | Evidence |
|---|---|---|
| SAFE-01–07 | Not run | No cross-server/session integration fixtures yet |
| XF-01/03/04/05/06 | Not run | No controllable SSE/API fault harness run |
| ED-01/02/03 | Partial | Merge, retry-policy, error-classification and revision-policy tests pass; bridge network/auth/outage-recovery injection passes; Workspace autosave/AI edit browser flow and restart remain unrun |
| SH-01/02/03/05, SH-06–11 | Partial | Queue bounds, React DOM unmount/remount, A/B terminal isolation, acknowledgement and queue-discard distinction tests pass; xterm input-lock and terminal network injection remain unrun |
| GT-02/07 | Not run | No isolated browser branch-switch/restore fixture run |
| TC-01 | Not run | No real run/Shell lifecycle browser observation |

### S1 gate result

**Not complete; do not start S2.** UI-019 Workspace save scenarios, UI-021 secure restart recovery, UI-024 full xterm/network behavior, and UI-033 real SSE recovery lack required browser/integration evidence. Windows WebView and required SAFE/XF/ED/SH/GT/TC cases remain open.

## UI-021 Windows secure-storage investigation

Microsoft documents `CryptProtectData`/`CryptUnprotectData` as current-user-and-machine scoped by default; the protected blob includes a keyed integrity check. `CRYPTPROTECT_LOCAL_MACHINE` broadens decryption to any user on the machine and is not appropriate for user drafts. See [CryptProtectData](https://learn.microsoft.com/en-us/windows/win32/api/dpapi/nf-dpapi-cryptprotectdata) and [CryptUnprotectData](https://learn.microsoft.com/en-us/windows/win32/api/dpapi/nf-dpapi-cryptunprotectdata).

DPAPI appears technically available, but this change does not add crash recovery: the current Desktop has no draft-recovery storage/bridge contract, and this pass did not implement or verify restrictive file ACLs, atomic encrypted writes, bounded retention, corruption handling, server/project/file binding, restore-time ETag merge, or deletion. No plaintext fallback was added. UI-021 remains unresolved; no Windows DPAPI round-trip or restart test is claimed.

## Progress mapping

| 53-row acceptance requirements affected | Implementation | API connection | Browser behavior |
|---|---|---|---|
| D9–D15 (diff comments and retries) | UI-016 target-bound editor state implemented | Existing comment API unchanged | Not run |
| D6–D7 (editing, autosave, conflict protection) | Typed save state, 3-attempt transient retry, manual save after cap, ETag reconfirmation implemented; secure restart recovery unresolved | Existing ETag/If-Match unchanged | Policy and bridge API injection tests pass; Workspace save, AI merge and reconnect browser flows not run |
| B5, C9 (Shell/run survives view changes) | UI-025/036 bounded target-aware queue implemented | Existing terminal API unchanged | Not run |
| E8–E12 (Git/branch safety) | UI-022 missing-file protection implemented; other Git paths unchanged | Existing filesystem/Git APIs unchanged | Not run |
| F2 (failure scenario evidence) | Unit tests added for server/session draft scope and Shell queue bounds | Not applicable | Browser evidence missing |

## 2026-10-17 S1 continuation — final integration pass

This section supersedes earlier “not run” entries only for the evidence explicitly listed here. The initial 12-test result above is historical; the latest frontend suite contains 26 tests.

| Issue | New implementation | React/API tests | Browser/Windows evidence | State |
|---|---|---|---|---|
| UI-019 | Workspace 409/412 now rereads the current server body and ETag, performs a three-way merge, preserves both sides, and stops autosave when conflicts remain. Existing typed retry policy remains independent of display text. | Seven Workspace DOM tests inject 503/retry/success, lost PUT response, edit during save, 412 conflict, 401, 404, retry cap/manual save, and project switch. Request count, body, ETag, and editor state are asserted. | Isolated browser save reached Saved and backend GET returned the edited file with ETag. AI-conflict browser scenario not run. | Implemented; partial integration evidence |
| UI-024 / UI-025 | Per-terminal process-lifetime queue serializes raw/form input across panel remount; connection change quarantines the old terminal. Unknown delivery stops later input. Pending inputs expire after 5 minutes; idle empty queue state is discarded after 30 minutes on the next queue lookup. Queue text is memory-only; app restart loses the lock/queue, which the warning states. Pane close does not call the Shell stop endpoint. | Actual React DOM remount tests hold request 1, remount, queue request 2, then assert strict order; a lost/failed request 1 prevents request 2, preserves the warning and disables input. Also tests terminal isolation, connection change, queue expiry and discarded-input notice. | Browser confirmed the shell remained running after pane/view changes and page reload; command output from the interactive form was inconclusive. Real network fault injection against ShellPanel/xterm was not run. | Implemented; browser lifecycle partial, app-restart limitation remains |
| UI-033 | API state now distinguishes transport loss, auth error, partial reachable API failure, SSE reconnect, resyncing, and online. Workspace remains available when only non-core routes fail; it pauses when both sessions and projects are unavailable. SSE reopen refreshes server state; connection epoch/refresh sequence guard stale responses. | 26 frontend tests include per-route 503, all-route network loss/recovery, 401/403, reachable upstream 502 vs bridge transport failure, status UI labels, refresh and resync state. Actual EventSource fault injection and stale connection response integration were not run. | Isolated browser showed normal connected UI; injected API/SSE outage UI was not run in browser. | Implemented; API/React partial, browser fault injection open |
| UI-021 | No draft persistence implementation was added. DPAPI current-user encryption is available, but atomic encrypted writes, restrictive ACL, corruption handling, bounded retention, identity binding, ETag merge, and deletion have not been implemented as a verified whole. | No encrypted recovery tests exist. | Windows WebView, DPAPI roundtrip, crash/restart and ACL tests not run. No plaintext fallback. | Unresolved; S1 gate blocked |

### Latest verification record

- Frontend: `npm test` — 26/26 passed; `npm run check` — passed; `npm run build` — passed.
- Go: root and Desktop each passed `go test ./...`, `go vet ./...`, and `go build ./...` (root tests completed successfully after the initial longer-running packages).
- API failure injection: frontend bridge tests — passed; this is API-adapter testing, not a deployed backend failure-proxy test.
- React: production `Workspace`, Shell queue status, and connection-status components exercised in DOM tests — passed.
- Browser: isolated local backend and UI exercised file edit/save (body and ETag verified), Git status (working tree shows one modified file), Shell process remaining alive across view/page changes, and fake local AI task remaining visible after navigation. Shell command output was inconclusive. Browser failure-injection flows were not run.
- Windows WebView: not run.
- Draft PR #45 is still based on `review/createcode-current`; preserve Draft state and do not merge.

### S1 gate

**S1 is not complete. Do not start S2.** UI-021 remains unresolved and mandatory SAFE/XF/ED/SH/GT/TC integration coverage is incomplete. In particular, no verified crash recovery exists; actual browser API/SSE failure injection, Windows WebView and Shell request-loss behavior are still open. The 136-feature CSV `Status` field is unchanged by this continuation.

## 2026-10-17 S1 final assessment and S2 handoff

This section supersedes the earlier gate wording above. The approved direction separates S1 product acceptance from permission to begin S2. S1 implementation work is closed for this pass; remaining items are recorded as release blockers and move into S2 automation or pre-release manual acceptance. This does not mark S1 accepted for release.

| Issue | Final implementation state | Executed evidence | Remaining acceptance / release risk |
|---|---|---|---|
| UI-016/017/020/022/034/035/036 | Prior S1 fixes retained. | Prior test record plus current full frontend suite and Go checks pass. | Browser-specific editor reanchor/session change and branch-switch scenarios remain in manual acceptance. |
| UI-019 | Typed retry policy, per-attempt current body/ETag check, bounded retry, 401/404/412 handling, merge, and manual retry implemented. | Workspace DOM failure injection covers retry, lost PUT, edit race, 412, auth/missing, cap/manual save and project switch. | Browser failure injection and save-versus-real-Git-branch-switch are pending. |
| UI-024/025 | Per-terminal queue survives panel remount, serializes requests and blocks on unknown result. App restart still clears the in-memory Shell delivery ledger and queue. | DOM remount/order/unknown-result tests pass; isolated browser observed server Shell process still running after view changes and reload. | Unknown-delivery lock persistence and duplicate-execution behavior across app restart need a secure durable contract and verification; treat as a release blocker. |
| UI-033 | Partial API failures, transport loss, auth, SSE reconnect, resync and stale connection responses are separated. | API adapter failure injection and connection-state component tests pass. | Actual browser EventSource disconnect/reconnect and status/approval resync failure injection remain pending. |
| UI-021 | **Partially implemented; not accepted for release.** Windows storage uses current-user DPAPI without `CRYPTPROTECT_LOCAL_MACHINE`; stores the complete versioned identity/base/ETag/draft record as ciphertext under `%LOCALAPPDATA%\CreateCode\Recovery`; sets the protected directory owner to the current user and a protected DACL with one current-user full-control ACE on the directory and existing records; writes ciphertext to a same-directory temp file, flushes it, then replaces with `MOVEFILE_REPLACE_EXISTING|MOVEFILE_WRITE_THROUGH`. Unsupported platforms fail closed. Draft identity is server/workspace/relative-file scoped. Limits: 4 MiB each for base and draft, 12 MiB encoded record, 100 records, 32 MiB total, seven days. At capacity existing drafts are preserved and new writes fail; expired records are removed. Recovery requires an explicit user action, re-reads current file+ETag, and performs a three-way merge; conflicts remain read-only until resolved. Confirmed save deletes the record; users can discard it. | Windows tests ran on this host: DPAPI current-user roundtrip, tampered ciphertext rejection, on-disk plaintext absence, protected DACL owner/current-user ACE, atomic replace, temporary-file cleanup, identity separation, corruption rejection, path validation, expiry/capacity, and deletion. React DOM tests verify no silent restore, ETag-based merge, conflict read-only, and deletion after confirmed save. | Wails WebView restart after process termination, actual recovery using the DPAPI-backed bridge end to end, different-user denial, power-loss injection, and Windows file ACL behavior under a separately provisioned account were not exercised. The 500 ms persistence debounce leaves a short crash window. Mark **release blocker: Windows WebView crash/restart acceptance pending**, not complete. |

### Final S1 verification and handoff

- Frontend: `npm test` — 30/30 passed; `npm run check` and `npm run build` passed. The additional tests cover explicit recovery discard and a branch removing an open unsaved file.
- Desktop Go on Windows: `go test ./...`, `go vet ./...`, `go build ./...`, and a Windows executable build to a temporary path passed. This run included the DPAPI and ACL tests.
- Root Go checks were run at the preceding S1 HEAD and passed. No root Go source changed in the final S1 UI-021 commit.
- React/API tests, isolated browser observations, and Windows native tests are different verification layers. No full Wails WebView recovery test is claimed.
- S1 classification: **implementation phase ended with release blockers remaining**. S1 product acceptance is incomplete; S2 development is authorized and begins from this S1 HEAD. Do not merge PR #45 or treat S1 risks as accepted.
- Open verification is assigned to S2 CI or pre-release manual acceptance: Wails Windows crash/restart and real DPAPI bridge recovery; Shell unknown-delivery across app restart; browser EventSource failure/resync; branch-switch save conflict; remaining SAFE/XF/ED/SH/GT/TC scenarios.
- `docs/archive/createcode-trace-136.csv` rows 34 and 127 now record Desktop implementation, API and behavior evidence. Their original backend `Status` fields remain unchanged.

## 2026-10-17 S2 CI implementation

S2 branch `ci/createcode-s2-regression` is based on S1 commit `bc0b0ef` (current-user ownership correction discovered by Windows CI). The existing root Go workflow job remains unchanged. Added independent CI-B Windows Desktop Go (format, test, vet, package build, Windows executable build), CI-C frontend (Node 24.17.0, locked `npm ci`, tests, type check, production build), and CI-D isolated safety regression jobs. CI-D runs session, terminal, Git, approval, and task tests plus React DOM save/recovery, API failure, connection and Shell remount/order tests. Test code uses temporary fixtures and does not contact external AI providers or require user API keys.

Local S2 validation on Windows: root `go test -count=1 ./...`, `go vet ./...`, `go build ./...`, and `go test -race -count=1 ./...` passed; Desktop `go test -count=1 ./...`, `go vet ./...`, `go build ./...`, and Windows executable build passed; frontend `npm ci` (0 vulnerabilities), `npm test` (30/30), `npm run check`, and `npm run build` passed. Isolated CI-D commands passed: Go `session`, `terminal`, `gitops`, `approval`, `run` packages and 28 React DOM tests. GitHub Actions results will be recorded after the S2 Draft PR starts CI. Linux runner behavior and actual Windows WebView crash/recovery are not established by local Windows checks.

First GitHub Actions run `39015472876`: root Go format/build/vet/test passed, CI-C passed, CI-D passed, and Windows Desktop failed at its formatting step before build/test. Windows checkout had converted Go sources to CRLF, so gofmt reported every file even though the same sources are formatted on this host. Refreshing the index with autocrlf disabled did not fix the runner's worktree; the Desktop job now explicitly normalizes Go sources to LF before checking formatting. This first run is not considered green; the corrected run must pass before S2 CI is reported successful.

The next Windows run confirmed the line-ending fix; Desktop Go build then exposed that the Wails module embeds `frontend/dist`, which does not exist in a clean runner checkout. CI-B now builds the locked frontend on Windows before Desktop Go build/test. The following run passed formatting and build/vet but the Windows ACL test found the recovery directory owner was inherited as a group instead of the current user. S1 commit `bc0b0ef` now sets the owner explicitly and is included as the S2 base. These runs are not counted green; the final full run is pending.

Final GitHub Actions verification on S2 HEAD `2c3720503deac2d98a24d7ce3e80041f1cfa7d5c`: push run [39016314391](https://github.com/nemuio-o/createcode/actions/runs/39016314391) and PR run [39016316404](https://github.com/nemuio-o/createcode/actions/runs/39016316404) completed successfully. In each run, root backend (`gofmt`, build, vet, tests, race), CI-B Windows Desktop Go (LF-normalized gofmt, embedded frontend build, Go build/vet/tests, Windows executable build), CI-C locked frontend tests/type check/build, and CI-D isolated Go/React regression jobs passed. Earlier failed runs were corrected and are preserved as failure evidence, not counted as acceptance.

S2 implementation boundary: CI-D covers the automated isolated Go and React DOM cases listed above. It does not yet provide full browser E2E, a real deployed API/SSE fault proxy, process-kill crash injection, or end-to-end Wails WebView recovery. These remain explicit manual/release checks; S2 does not resolve the S1 product acceptance blockers.

## S6/S7 follow-through (2026-10-17)

S6 final search corrections are recorded in `docs/createcode-ui-acceptance-2026-10.md`: session cwd ownership now reaches event/tool-intent documents, mounted search follows Ctrl+F/Ctrl+Shift+F scope requests, and snippets use the field that actually matched. Targeted Go and React DOM tests passed; repeated 1,000-document rebuild samples remain 7.58–8.97 seconds and about 60.5–60.7 MB allocated. S6 follow-up Actions run [39036496029](https://github.com/nemuio-o/createcode/actions/runs/39036496029) passed for `048245d`; shortcut behavior was verified in an isolated browser fixture, while real backend search and WebView remain unverified.

S7 implementation is a separate branch and Draft PR. Home project scope, exact task status mapping, explicit global-only bulk-read behavior, supported Settings category search, 412 conflict choices retaining local edits, and News URL handling were added without changing the original 136-feature backend Status column. A disposable browser/API fixture confirmed the principal Home/Settings interactions at the requested widths. React DOM and API-layer tests are not a substitute for native WebView, production-backend integration, or high-volume notification testing; those remain acceptance work. No S1 release blocker is cleared by S7.

S7 HEAD `07b50ece2876dbca12e921035b1883b1f4d1b6d8` is on `ui/createcode-s7-home-settings` with Draft PR [#51](https://github.com/nemuio-o/createcode/pull/51), based on `ui/createcode-s6-search`. Local root `go test -race -count=1 ./...` passed. S7 GitHub Actions run [39036866240](https://github.com/nemuio-o/createcode/actions/runs/39036866240) was still running at the time this note was prepared; do not treat it as green until all jobs finish. The untracked session log is excluded from commits.

### S7 final correction and S8 integration (2026-10-17)

S7 final correction commit `4e19dc96a9790d489676d8cd77bb6dbf63acc939` is pushed to `ui/createcode-s7-home-settings`. It guards Settings writes and 412 re-reads with connection URL/generation, clears stale Home project scope only on server/project invalidation, and matches Home approvals to exact run IDs. Nine focused tests and the 71-test frontend suite passed. PR #51 remains open, Draft, and based on S6. Initial Actions run [39040312538](https://github.com/nemuio-o/createcode/actions/runs/39040312538) exposed an intermittent TempDir cleanup race in `TestAsyncPromptReturns202AndRuns`; the explicit rerun of the same run completed successfully across root Go/race, CI-B Windows Desktop, CI-C frontend, and CI-D safety regression jobs.

S8 branch `ui/createcode-s8-final-acceptance` was created from that S7 final SHA. The browser-dev bridge now supports an isolated loopback address override with validation tests, allowing the browser harness to run on port 9148/9149 while preserving the existing 9147 service. A real browser against the disposable API/fake executor verified project/session creation, task send/completion and event presentation, Shell creation plus pane-hide continuity, and 1600-600px viewport overflow. Search rebuild measured 9.500 s / 60,676,952 B per 1,000 documents. These results and limits are recorded in `docs/createcode-ui-acceptance-2026-10.md`.

S8 added lazy loading for the existing safe Markdown renderer. The initial JS bundle measured 512.67 kB before the change and 346.44 kB afterward (gzip 158.39 kB to 106.96 kB); a 165.28 kB Markdown chunk loads when conversation content needs it. The new Conversation React DOM test passed, and final frontend suite passed 72/72 with type-check/build.

The isolated second browser harness also passed (74.106 s): it created a project/session through the UI and displayed the fake executor's stored response as a completed Build run using the lazy Markdown chunk. At 1600–600 CSS px, document width equaled viewport width; Shell ID remained running after pane hide/restore in the first harness. Root Go test/vet/build and full race passed locally; Desktop Go test/vet/build and CI-D Go package tests passed; search rebuild measured 9.500 s / 60.7 MB per 1,000 documents. The final PR/Actions result is pending.


## S9 blocker work (2026-10-18)

S9 branch `release/createcode-s9-blockers` is based on S8 HEAD `5d491f37c8b7b6feecc75f9b89fda4d37cec1ff6`. Initial implementation commit `733536777c2ce05ac9fb5ee102e19237c4ed454e` is on Draft PR [#53](https://github.com/nemuio-o/createcode/pull/53), based on S8. Existing untracked `docs/createcode-session-log-2026-10.md` was preserved and excluded. The original 136-feature CSV and its backend `Status` column were not changed.

| Area | Implementation / API | Executed evidence | Status and remaining risk |
|---|---|---|---|
| Browser recovery isolation | `-browser-dev` no longer initializes the user's DPAPI recovery store; `/desktop-api/drafts` fails closed with 501. Normal Desktop initialization is unchanged. | Started the actual browser-dev server and requested the draft endpoint; received 501. Compared the normal recovery directory before/after; file metadata was unchanged. Desktop Go isolation tests pass. | Implemented and verified at bridge/browser-dev boundary. Native WebView not exercised. |
| Async run cleanup | Prompt and diff-comment background runs are counted; tests wait for final ledger/notification writes before test storage cleanup and report timeout. | `go test ./cmd/createcode -run '^TestAsyncPromptReturns202AndRuns$' -count=25` passed; targeted async test repeated within broader focused tests. | Implemented and locally verified. No unconditional retry was added. |
| Markdown chunk failure | Failed lazy import retains original message text, exposes a formatting retry, and clears rejected import cache. | React DOM regression covers loader rejection/retry; `npm test` passed 75/75. | Implemented and tested for import rejection. Browser network/cache invalidation and tab-close timing were not separately injected. |
| Shell unknown delivery | Each Shell POST is preceded by a localStorage record containing only terminal identity and UUID operation IDs, never command text. Server POST idempotency ledger records/replays the request and a terminal-scoped status GET exposes unknown/in-progress/stored response state. UI remains locked after restart until user inspects output and explicitly acknowledges; absent ledger fails closed. | React DOM remount/restart tests and backend idempotency/status tests pass. Windows replay test verifies the same key does not write twice. Isolated real browser used a real ConPTY for `ver` and `echo hi`; an earlier `echo S9_SHELL_SMOKE` produced malformed output. Direct-manager Windows ConPTY stress also intermittently corrupted command input. | Safety improved, but the browser anomaly and PTY stress failure remain unresolved. No low-level ConPTY change is included because the failure was not yet isolated safely. Local safeguard is lost if browser/app data is cleared; server idempotency records expire after 24 hours. |
| Windows recovery | Browser-dev access to the normal DPAPI store is isolated. Existing DPAPI implementation and tests remain unchanged. | No Wails process-kill/restart recovery, alternate-user denial, power-loss or actual WebView integration run was available. | UI-021 remains release blocker; do not claim crash-recovery acceptance. |
| API/SSE, Git, Editor/Diff, resources | Existing API failure, save, Git confirmation and Shell safety React tests retained. | Frontend suite and isolated API smoke passed. No controlled browser SSE/API fault proxy, Git remote response-loss, Editor IME/undo, startup/RSS or 10k search benchmark was run in this pass. | P1 acceptance remains incomplete. |
| S9-SH-01 (new) | Windows ConPTY input sporadically arrives/repaints as malformed command text during repeated rapid inputs; exact trigger in the console input path is unresolved. | `TestConPTYPersistsInputResizeAndStop`: 2 failures in 25 runs under parallel load and 1 failure in a serial 10-run attempt; isolated browser also observed one malformed first marker command. Existing single/full suites pass. A prompt-marker experiment did not resolve it and was reverted. | Unresolved P0/P1 Shell safety issue. No low-level fix or successful stress rerun is claimed. |

### S9 verification results

- Frontend: `npm ci` passed with 0 reported vulnerabilities; `npm test` passed 75/75; `npm run check` and `npm run build` passed. CI-D React set passed 34/34.
- Desktop Go on Windows: full `go test -count=1 ./...`, `go vet ./...`, `go build ./...`, and Windows executable build passed. Browser recovery isolation tests passed.
- Root Go: `go test -count=1 ./...`, `go vet ./...`, `go build ./...`, and `go test -race -count=1 ./...` passed on the Windows host. CI-D Go package tests passed. Separate ConPTY stress exposed intermittent command-input corruption: 2 failures during `-count=25` under parallel load and 1 failure during a serial `-count=10` attempt. Experimental prompt-marker changes were reverted because the test still failed; no low-level terminal change is included. Root cause/remediation are unresolved despite the normal and race suites passing.
- Browser/API: `TestDesktopBrowserHarness` passed against a disposable local API, temporary Git workspace and fake executor, with no external AI provider. Visible browser interactions created a session, submitted a prompt and displayed the completed fake run. A disposable Windows ConPTY accepted `ver` and `echo hi`; one marker command failed as described above. This is not native Wails WebView acceptance.
- GitHub Actions: implementation commit `733536777c2ce05ac9fb5ee102e19237c4ed454e` passed all jobs in run [39045723941](https://github.com/nemuio-o/createcode/actions/runs/39045723941); documentation follow-up `3c1b77d82d28cf95b33dbe7d578ec537443298d0` also passed all jobs in run [39046085695](https://github.com/nemuio-o/createcode/actions/runs/39046085695). The final documentation commit's CI is checked separately.
- `git diff --check`: rerun after documentation updates.

### S9 acceptance decision

S9 implementation work is in progress, but **S9 implementation phase is not complete** until the Windows ConPTY intermittent input issue is resolved or characterized with reliable evidence, final Actions pass, and the remaining P0/P1 API/SSE and Git/editor integration checks are addressed or explicitly accepted. Product acceptance is **incomplete**. Windows WebView, actual DPAPI-backed crash recovery after forced process termination, separate-user access denial, power-loss behavior, and the full 53-requirement item-by-item runtime re-audit remain release blockers. Do not advance to a later stage based on this partial evidence.

### S9 final recheck (2026-10-18)

The prior ConPTY stress evidence was based on searching the raw VT output byte stream for a contiguous display string. The assertion could fail when the terminal emitted cursor movement and redraw sequences, so the 3/35 prior failures do not establish that command input was corrupted. The browser marker anomaly was not reproduced through actual Shell-panel interaction in this pass; xterm behavior remains unverified.

The Windows tests now verify marker files rather than raw output. Direct process startup/input, Manager sequential writes, Japanese input after switching to UTF-8, a 20-command burst with resize interleaving, and a 2048-character command all passed the recorded 20–60 repeat runs. The four terminal tests passed together for 25 repetitions. The HTTP idempotency replay test passed 20 repetitions and observed the side effect once. These are direct process/Manager/HTTP observations, not browser xterm evidence.

Partial/failed writes now produce `ErrInputOutcomeUnknown`, surfaced as HTTP 503; the existing client classifies that as ambiguous and preserves its delivery guard. Input, resize, stop and process teardown share a terminal lock, preventing interleaving or close during a write. The Win32-input writer continues only from bytes not yet written and never retries the original command. Durable idempotency-store errors now stop before request dispatch. Test-only short writes prove one write attempt and no retry.

### S9 implementation work wrap-up (2026-10-18)

The isolated browser verification was extended through the real Shell panel on `127.0.0.1:9148`, connected only to `TestDesktopBrowserHarness` and a temporary Git workspace. A test session and two ConPTY terminals were created. One unique command, `echo S9_BROWSER_UI_MARKER_20261018>shell-ui-marker.txt`, was submitted once from the Shell input form. The UI displayed the command in xterm output and did not show an error; however, the test file stayed length 0 and remained open while the Shell process was running. A single Enter key from the xterm did not produce a marker. The process was stopped through the Shell UI and the command was not retried. The second Shell received no input and was stopped. This is a real browser Shell interaction with an **unconfirmed execution result**, not evidence of a completed command or a duplicate execution. No HTTP response-loss fault was injected, so the browser's unknown-result warning/acknowledgement flow remains unverified.

This observation narrows but does not identify the cause of `S9-SH-01`: the Shell UI can show submitted/echoed input while a side-effect marker has not completed. Terminal `running`, input-request acceptance, displayed echo and command completion are separate states. The S9 change prevents automatic resend after an ambiguous partial write, but the Shell UI has no positive completion contract for arbitrary commands. Do not infer command completion from an empty composer or echoed text. Keep Shell reliability as a P0 release blocker until the acceptance procedure below passes; existing direct ConPTY/Manager/HTTP marker tests remain successful evidence only for those layers.

Windows Wails WebView recovery was not exercised in this run. The host is Windows and a GUI session exists, but native UI automation for the Wails window was not available through the active browser-control surface. The repository's browser-dev mode intentionally returns 501 for secure recovery and cannot stand in for WebView/DPAPI acceptance.

S9 implementation work is **closed for now with acceptance outstanding**. This is not S9 feature acceptance or release approval. Before release, on a disposable user profile and project: (1) run the built Wails executable with a test-only `LOCALAPPDATA`, isolated API/database and no provider credentials; (2) edit a file, confirm only encrypted draft bytes exist, force-kill the Wails process, restart as the same user, and explicitly inspect restore/ETag merge/conflict/discard/save deletion; (3) repeat with a different Windows user and a corrupted ciphertext record; (4) through the real Shell panel, send a unique side-effect command once after resize/startup, wait for the exact file content/count, and separately drop the HTTP response after the server accepts the request to confirm the UI blocks further input and requires output review before acknowledgement. Record request state, process-side effect, Shell output, and ETag independently. **Release is prohibited** until Shell side-effect/exact-once and unknown-result checks and Windows WebView crash/restart recovery pass. If unavailable, keep these as release blockers with evidence attached.

The local Shell request ID is stored client-side without command text. If browser storage is cleared, the API cannot enumerate unresolved per-terminal operations; server idempotency rows expire after 24 hours. These guarantee limits remain unresolved. The existing S9 UI/API/DPAPI risks are not cleared by beginning S10.

The isolated browser harness was explicitly completed and cleaned up. It did not touch the user's normal database or recovery store. `docs/createcode-session-log-2026-10.md` remains untracked and was not staged. The 136-feature backend `Status` values remain unchanged.

| Area | Result |
|---|---|
| Shell operation IDs | Client persists UUID IDs only, not command text. Tests cover storage write failure, corrupted restoration, React restart/remount, terminal/server isolation, status lookup, missing record, 24-hour expiry (`unknown`), request-key collision/mismatch, and HTTP replay. Clearing browser storage while a server row remains cannot currently enumerate unknown IDs; server records also expire after 24 hours. This is an unresolved P0 safety risk. |
| P1 tests | Full API and SSE regression tests, temporary local bare Git remote tests, comment/async-run and editor-save React tests ran. A new bare-remote failure-injection test rejected divergent `--ff-only` pull and non-fast-forward push and verified local HEAD/file integrity. No actual browser failure injection for SSE loss, hosted remote permission rejection, Editor IME/Undo/Redo or multi-file Diff comments was performed. |
| DPAPI | Windows unit tests for current-user encryption, ACL, encrypted atomic file storage, corruption, expiry and deletion pass. |
| Wails WebView | Not tested. The browser-dev UI loaded against a disposable test API, but no Shell click/typing occurred. No native Wails app force-close/restart and draft recovery/ETag conflict flow was run. |
| CI/local checks | Frontend 77/77, type-check, build, root Go full tests/vet/build, Desktop Go test/vet/build, CI-D packages, and `git diff --check` pass. Full root race suite passed before the new Git failure test; that test passed under a targeted race run. GitHub Actions after push remains pending until observed. |

The original 136-feature backend `Status` values were not changed. S9 implementation-phase completion remains **not claimed** because actual xterm input/recovery was not observed, terminal-level recovery discovery is unavailable if local state is cleared, and the Wails WebView crash-restart acceptance remains unverified. Product acceptance remains incomplete; do not proceed to S10.

The short-write test was run against the prior `Manager.Input` path and failed with a short process write incorrectly returning success. The new length/error classification made the same test pass after restoration of the fix. The initial frontend 76/77 run was caused by an ineffective JSDOM storage-proxy override in the test itself; replacing `window.localStorage` made the targeted safety tests pass 8/8 and the final frontend suite pass 77/77.
