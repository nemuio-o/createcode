Task: preserve-codex-cli-role-failure-reasons-20261020

The inspected local run report for reproduce-backup-show-revision-race-20261020 records developer_incomplete, authentication available, MXC available, Developer exit 1, seven event lines, empty summary, and empty diagnostics. The harness previously counted stdout lines but discarded structured stdout failure events. Consequently the original CLI failure reason is unrecoverable from this report. Successful account allowance and a minimal read-only invocation do not establish why this separate role invocation failed. The interrupted task was not replayed.

Changed scripts/autonomy/codex-cycle.ps1: nonzero role diagnostics retain the last 16 recognized event types, parsed/invalid/omitted counts, and fixed reason categories from top-level error messages, turn.failed error messages, and stderr. Unknown event types become other; unknown messages become redacted_unknown. No arbitrary event fields, identifiers, messages, stderr, prompts, or output are added to failure diagnostics. Successful-role diagnostics and existing report fields are unchanged. The diagnostics field is now an object on nonzero exits; consumers expecting a string must account for this.

Changed scripts/autonomy/director.test.ps1: regression assertions cover bounded event retention, malformed JSON, nested errors, transport classification, unknown-message redaction, empty output, and updated failure stderr categories. The fake rate-limited role now emits seven events with private markers; report assertions require the terminal reason and reject private markers.

Validation: focused diagnostics assertions extracted from director.test.ps1 and executed against the actual harness function passed. PowerShell parser checks passed for both changed scripts. Director harness was attempted using an isolated copy with the linked-Git fixture omitted and Get-GitReviewContext replaced with a constant, to respect the explicit no-Git constraint. First attempt failed on denied temporary state-file moves. Retrying with TEMP/TMP inside the workspace reached the blocking-Developer fixture but failed because Get-CimInstance could not access CIM resources during runner identity attachment. No full harness pass or seven-event integration pass is claimed. No actual CLI role or paid API was invoked.

Reviewer/Director: please adjudicate the bounded categorical diagnostic policy and report-field type change, and run the unmodified Director harness on the host. Full integration verification remains blocked by this sandbox. Unknown errors deliberately retain no free-form reason; the original failure cannot be reconstructed. Existing project changes and release blockers remain outside this task; no product acceptance is claimed.

## Host integration update

The host/controller ran the unmodified full harness after the MXC-only attempt:

```powershell
pwsh -NoProfile -File scripts/autonomy/director.test.ps1
```

Result: PASS, exit 0, `Director harness: PASS`. This includes the seven-event
failure report assertion, secret-marker exclusion, malformed and nested event
handling, prior Director state-transition cases, and the task-scoped
untracked-review-snapshot regression. This is a synthetic host/controller
integration test; it does not reveal the original Codex failure reason, prove
that all future CLI errors can be categorized, or test product acceptance.
The earlier MXC limitation was CIM access denied; it was not treated as a code
failure, and the host test passed without changing sandbox policy.
