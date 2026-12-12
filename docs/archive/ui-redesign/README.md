# CreateCode Desktop UI redesign

## Scope

Draft PR [#58](https://github.com/nemuio-o/createcode/pull/58) on `ui/createcode-desktop-redesign` is based on `ui/createcode-newsection-goal-todo` (PR #57). It changes visual hierarchy and duplicate error presentation while preserving the S12 acceptance blockers and existing API, tab, editor, shell, and recovery behavior.

## Before and after

The before image is the user's supplied current-UI reference. The after image was captured in isolated Chromium at the same 1917 by 955 CSS-pixel viewport against the local browser-development server. It was not connected to a provider or the normal DPAPI store; sending remained unavailable in that environment.

- Before: `docs/archive/ui-redesign/createcode-before.png`
- After: `docs/archive/ui-redesign/createcode-after.png`

## Changes

- Reduced sidebar and right-workspace visual weight and aligned their surfaces with the central conversation area.
- Made titlebar and tab-bar controls quieter, compact, and consistent with the provided reference.
- Centered and narrowed the New section composer, clarified its task-first heading, and retained its mode/model controls and fail-closed recovery state.
- Kept an explicit model placeholder when the model list is unavailable so the control is not an unlabeled arrow.
- Removed the duplicate New section copy of the global API error and deduplicated identical messages from a refresh cycle.
- Kept real Goal and Run data conditional; did not invent Goal or To-do content.

## Browser measurements

Isolated Chromium at 900 CSS-pixel height reported no document-level horizontal overflow and no page errors at each width:

| Width | Sidebar | Conversation | Workspace | Result |
| ---: | ---: | ---: | ---: | --- |
| 1600 | 220 | 1020 | 360 | Pass |
| 1440 | 220 | 860 | 360 | Pass |
| 1280 | 220 | 714 | 346 | Pass |
| 1024 | 208 | 516 | 300 | Pass |
| 900 | 200 | 420 | 280 | Pass |
| 760 | 200 | 560 | hidden by default on narrow layout | Pass; both panes switch and return |
| 600 | 200 | 400 | hidden by default on narrow layout | Pass; both panes switch and return |

The mobile tests clicked the titlebar Workspace toggle in both directions. At 1280, the test created a New section tab, switched to Home, and verified the tabs remained open. One fixed plus button was present and New section tabs contained no icon at all widths.

Dark mode was visually inspected at 1280 pixels. Light mode was checked at every listed width.

## Verification

- `npm test`: passed, 109 tests.
- `npm run build` (includes TypeScript check): passed after the final frontend code change.
- Root Go `go test ./...`: passed.
- Desktop Go `go test ./...`: passed.
- Root Go `go vet ./...` and `go build ./...`: passed.
- Desktop Go `go vet ./...` and `go build ./...`: passed.
- `git diff --check`: passed after the final source, test, and screenshot changes.
- GitHub Actions runs `39123212116` (source commit `dd0e411`) and `39123256757` (source commit `68b89c9`) both failed within seconds with no steps recorded and no logs available. No code-level CI failure was observed; remote CI is unverified because runners did not start. No manual rerun was issued.

Browser checks used the local browser-development server and isolated Chromium. They did not exercise a live AI provider, Shell process, Windows Wails window, DPAPI recovery, ConPTY, or user data.

## Acceptance boundary

S12 remains incomplete. Windows Wails native window acceptance, DPAPI force-close recovery, S9-SH-01 ConPTY input acceptance, and any GitHub Actions runner/billing limitation remain separate blockers. This visual change does not mark them resolved.
