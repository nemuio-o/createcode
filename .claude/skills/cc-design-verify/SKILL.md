---
name: cc-design-verify
description: Check a visual change to the CreateCode desktop app (desktop/frontend) on the real screen before calling it done — start the isolated test environment, open it in the Browser pane, measure left edges and padding against DESIGN.md, take before/after screenshots at 1280×720 and 375px in light and dark, and run the type check and tests. Use it after any CreateCode CSS/TSX change that affects the look, before opening or updating a PR, and whenever the user asks 「確かめて」「見せて」「スクショ」 or whether something lines up.
---

# CreateCode: verify a design change

The pass/fail bar is `DESIGN.md` section 9. Never describe a screen as checked from reading code alone — the report says what was measured and what was not.

## Safety first (why the env exists)

The real database is `~/.createcode/createcode.db` and the user runs their own `createcode-server.exe`. Test runs must never touch either. `scripts/design_env.py` gives the server a temp DB, config, HOME, USERPROFILE and APPDATA and a loopback fake model, so nothing reaches a real provider. Stop it with TaskStop when done — never kill processes by image name, which would hit the user's own server.

## Order (DESIGN.md 9)

Deterministic checks first, then role-based behaviour, then screenshots — never the other way round, because a screenshot that looks fine hides missing labels, dead buttons and off-screen controls.

1. Deterministic: type check, tests, `spacing_audit.py`, and an accessibility pass (main landmark, skip link, no `<div>` buttons, labelled inputs, named icon buttons, heading order, contrast, reduced motion). Adding, disabling or loosening any check setting (axe rules, `spacing_audit.py` exclusions, the known-violations list, thresholds) needs the user's explicit approval — never do it to get green, check the diff for it, and say in the PR whether check settings changed. Removing a fixed entry from the known-violations list is fine.
2. Behaviour: find the main controls by role and accessible name and confirm they are inside the viewport at each size; run five scenarios with the PRODUCT.md section 4 data — a decision waiting (plan or command approval, also rejected), running then stopped mid-run, retry from the failed step (not a full restart), long text / failure / empty / partial / unknown value, and keyboard-only Tab — and run axe on the real render (`@axe-core/playwright` once it is installed) so contrast, focus visibility and landmarks are checked too.
3. Screenshots with animations off and fixed data: critique in two passes — first the image alone (broken layout, uneven spacing, clipped text, missing state, looks like a generic AI chat), then the code (tokens, allowed components, DESIGN.md mismatches) — turn that into fixes, apply — at most 3–4 rounds, then rerun all tests.
4. Baseline images are updated by the user only.
5. Report problems as Target / Failure / Artifact / Expected.

## Steps

1. **Build** (from the worktree):
   - frontend: `cd desktop/frontend && env -u NODE_ENV npx vite build`
   - binaries, once per session into the scratchpad: `go build -o <scratch>/bin/createcode-server.exe ./cmd/createcode-server` and `cd desktop && go build -o <scratch>/bin/createcode-desktop.exe .`
2. **Start the env in the background:**
   `python -I .claude/skills/cc-design-verify/scripts/design_env.py <scratch>/bin/createcode-server.exe <scratch>/bin/createcode-desktop.exe <worktree>/desktop <scratch>/env-out`
   Read `<scratch>/env-out/env.json` for the `ui` URL (ports change every run). Do not print the token or keys.
3. **Make the states you need:** send prompts in the app — `PLAN_PROBE …` for the plan steps card, `SUBMIT_PROBE …` for a plan waiting in the decision box, `TRUNC_PROBE` / `FILTER_PROBE` for an answer stopped at the length limit / by the safety filter, `ASK_PROBE` for an `ask_user` question (two questions: Scope, one answer; Checks, multi-select with a custom answer allowed — the run waits until it is answered, then the model replies `ASK_DONE` with the answers), `WRITE_PROBE` for the agent to write `notes/proposal.txt` with `alpha`/`beta`/`gamma` (commit a base version of that file in the work folder first, so the diff lists the file itself rather than an untracked `notes/` folder; then edit it by hand to check the "back to the AI's version" bar in the diff, and restore it), a plain prompt for a finished run. The fake provider also logs the tool result head of `ASK_PROBE` and `WRITE_PROBE` to `provider.jsonl`.

   **Resumable run (`RESUME_PROBE`):** the "resume" button only shows for a failed bounded goal run stopped at the turn limit. Create one through the API against `env.json`'s `api_port`, with the token and an `Idempotency-Key` header on both POSTs:

   ```json
   POST /api/v1/prompt
   {"sessionID":"<session id>","prompt":"RESUME_PROBE","mode":"plan",
    "goal":"probe goal","done":"exit 1","maxTurns":1,"async":true}
   ```

   The fake model answers plain text `RESUME_NOT_DONE` (only text replies count as turns, and the done command `exit 1` fails), so the run fails with `stop_reason: "max-turns"` and has goal + done_cmd. Poll `GET /api/v1/runs/<runID>/detail` until `run.status` is `failed` and `run.stop_reason` is `max-turns`; its `resume` object should be `{"eligible":true}`. Then `POST /api/v1/runs/<runID>/resume` with `{"maxTurns":1}`; the resumed run's prompt is the server's resume instruction, so the fake model answers `RESUME_DONE`. The source run's detail then reports `{"eligible":false,"reason":"already_resumed","resumed_run_id":"<child id>"}`.
4. **Measure** at 1280×720 (`resize_window` width/height) with `scripts/measure_edges.js` in `javascript_tool`. Pass: each group `aligned: true`, card text insets equal (12 + border), `horizontalOverflow: false`. Repeat at 375px (`preset: "mobile"`) and in dark (`colorScheme: "dark"`). Reset the viewport to `desktop` afterwards.
5. **Screenshots:** before and after of each screen you changed, same size and state, saved in the scratchpad; send the important pair with SendUserFile.
6. **Checks** (in `desktop/frontend`):
   - `npm run check` (types, including `e2e/`) and `env -u NODE_ENV npm test` (includes the jsdom axe test `src/a11y.test.tsx`).
   - `npm run check:design`: ESLint (`jsx-a11y`, raw colours, `window.confirm`), Stylelint (raw colours and radii, negative letter-spacing, `vw`/`clamp()` font sizes) and the spacing audit, each against its known list (`eslint-suppressions.json`, `stylelint-known.json`, `spacing-known.txt`).
   - `CC_E2E_SERVER=<scratch>/bin/createcode-server.exe CC_E2E_DESKTOP=<scratch>/bin/createcode-desktop.exe npm run e2e`: the five scenarios on the 8 reference windows with axe on the real render (it starts and stops its own isolated env). Known findings: `e2e/known-findings.json`. Screenshots are attachments in `e2e-report/`.
   - Fixed something on a known list? Shrink the list: `npx eslint --prune-suppressions`, `npm run lint:css -- --prune`, `npm run check:spacing -- --prune`, `A11Y_KNOWN=prune`, `E2E_KNOWN=prune`. Growing a list (`--suppress-all`, `--write`, `A11Y_KNOWN=write`, `E2E_KNOWN=write`) needs the user's approval.
7. **Report** (in Japanese for this user): measured numbers before → after, what passed, and what was not checked (e.g. the Wails window, screen reader).

## Outside skills worth pulling in

- `ui-design-review:ui-review` or `design-critique` for a ranked look at the result once the numbers pass.
- `webapp-testing` when a flow needs scripted clicks.
