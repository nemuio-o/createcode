# CreateCode S9 closeout and S10 redesign

Date: 2026-10-18

## S9 closeout

- S9 branch: `release/createcode-s9-blockers`
- Verified S9 HEAD: `860256d918a52855622af5a3f6251dd8b344d310`
- PR #53 remains Draft and unmerged; no S1-S9 PR was merged, closed, or retargeted in this work.
- Implementation work is paused at this boundary; product acceptance remains incomplete.

A disposable local API and fake executor were used for the Shell browser inspection. The UI displayed the typed command, but its test-only file side effect remained empty (`0` bytes). The shell echo therefore did not prove execution. The command was not resent, and no command-result-unknown fault was injected. Shell UI delivery and unknown-result protection remain unaccepted. Existing direct ConPTY side-effect test evidence is separate and does not prove the full Desktop/WebView path.

A real Windows Wails WebView forced-termination/restart and DPAPI recovery run was not possible in this environment. Product release remains blocked pending that acceptance, including same-user recovery, latest ETag conflict handling, discard, corruption and other-user denial. Local send-record loss and server idempotency record expiry after 24 hours remain explicit delivery guarantee limits.

Windows acceptance procedure: use a disposable Windows user and test server/workspace; create a distinctive unsaved editor draft; confirm only the DPAPI-protected record exists; terminate the Wails process; relaunch as the same user; verify recovery prompt and latest ETag; exercise restore, conflict, discard, corrupt record, and different-user denial; confirm successful save removes the record. For Shell, use a disposable test command writing a unique marker file and verify its side effect exactly once at the direct ConPTY, Manager, HTTP, Desktop bridge, and browser layers. Never retry an ambiguous short write automatically.

## S10 implementation

S10 branches from the S9 HEAD above as `ui/createcode-s10-redesign`, with comparison target `release/createcode-s9-blockers`.

- Added unified Home, Search, New section, project and session tab state, including optional group labels, reordering and safe restore.
- New section drafts are isolated per section. First session creation uses an idempotency key; an ambiguous result retains the same request identity, blocks changed prompt replay and avoids duplicate session creation. Once created, the same tab converts to the session.
- Sidebar has a persistent search field and expandable scope/type/period filters reusing the existing S6 search API.
- To-do displays actual run state; collapsed view shows only active runs, expanded view shows observed run states. Structured task subtasks are not supplied by the API.
- Added session model persistence through an ETag-guarded API update. Existing Ask/Plan/Build/Architect selections follow the current supported UI/server mode contract.
- Existing workspace file attachment API accepts workspace-relative paths; arbitrary local file upload is not provided and is not simulated.
- The old Home session-creation dialog was removed so Home, sidebar and tab-bar entry points use the New section flow.

### Browser evidence

Real browser operation used the local isolated API and fake executor (no external AI API). Verified New section creation, workspace-relative file attachment, actual session creation and same-tab conversion, assistant response display, two isolated New section drafts, scoped Search filters and matching result, model persistence, optional tab grouping, tab close without session deletion, Home/Search navigation, running task continuation through tab switches and closing/reopening its tab, and Shell process continuity when the panel is hidden and shown. No Shell command was sent in S10 continuity check.

At 1600, 1440, 1280, 1024, 900, 760 and 600 CSS pixels, browser measurements showed document width equal to viewport width; at 600px the main pane was 400px and the workspace pane could be shown and returned from. Live browser screenshots were visually inspected at these widths. The saved baseline is `docs/archive/createcode-s10-before.png`; no comparable post-change image artifact is retained, so visual comparison is recorded from live inspection, not a committed screenshot pair. Windows WebView remains unverified.

### Tests and acceptance limits

- Frontend: `npm test` passed (81 tests), `npm run check` passed, and `npm run build` passed after the Home-flow cleanup.
- Root Go: `go test ./...`, `go vet ./...`, and `go build ./...` passed. Desktop Go: `go test ./...`, `go vet ./...`, and `go build ./...` passed. CI-D targeted tests passed. Root targeted `go test -race` passed for cmd/createcode, session, terminal, gitops, approval and run.
- Browser: local real frontend + isolated API/fake executor scenarios above; this is distinct from React DOM tests.
- GitHub Actions run [39055048525](https://github.com/nemuio-o/createcode/actions/runs/39055048525): all four jobs passed (Linux Go/race, CI-D, Windows Desktop Go, Frontend).
- S1-S9 release risks, including Windows DPAPI/WebView and Shell unknown-delivery acceptance, remain open; S10 does not grant product release approval.
