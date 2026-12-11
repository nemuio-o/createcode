# Disposable bulk export authorization reproduction

Task: `reproduce-bulk-export-authz-20261019`, 2026-10-19.

**Demonstrated disclosure:** authenticated non-admin subjects A and B can each
read the other's private temporary session through GET `/api/v1/export` in the
current working tree. This is runtime evidence, not merely a missing test.
No product code or authorization policy was changed; the privacy acceptance
boundary and existing release blockers remain open.

Baseline: HEAD `b20df778e4565e5f66d5ad742d9c3509afe233cf`, Go 1.27.0,
Windows/amd64, with existing dirty/untracked authorization work preserved.
Repository discovery and explicit checks through C:\ found no AGENTS.md.
Executed the disposable plan in `audit-authz-evidence-freshness-20261019.md`.
Results apply to this working tree, not clean HEAD or a deployed service.

## Fixture and assertions

Added `cmd/createcode/serve_bulk_export_authz_repro_test.go`, containing
`TestBulkExportTwoSubjectDisclosureReproduction`. It uses `newTestServer`, a
test-managed SQLite database and temporary workspace root, and a loopback
`httptest` HTTP server. Invented bearer tokens represent A and B with `read write`
and no admin scope; a synthetic server token enables authentication but is never
used for export requests. Distinct idempotency keys create A/B temporary sessions
through HTTP. Titles and one distinct message per session are seeded through the
store. A third ordinary shared session is the control. The fixture asserts all
three IDs/CWDs/titles and message markers before probing. Bodies, tokens, actual
IDs and temporary paths are not printed.

| Probe | Observed and asserted result |
| --- | --- |
| Missing and invalid token, bulk and A per-session export | 401; no private markers |
| A and B own per-session exports | 200; exact exported fixture contents |
| Both subjects, shared per-session export | 200; exact shared contents |
| A reading B and B reading A per-session export | 404; no stored CWD/title/message; error reflects the already-requested ID |
| A and B bulk export, `limit=1000` | Each 200, one complete page, all three full exports, including foreign ID/CWD/title/message |
| A and B bulk export, `limit=1` | Each three 200 pages; same foreign disclosure; all three unique IDs, no skipped/duplicate records |
| Pagination metadata | `total=3` on every page; offsets 0,1,2 and next offsets 1,2; complete only on last page, no final next offset; stable positive snapshot per subject's traversal |
| GET preservation | Store exports before/after deeply equal, including all three sessions, all three messages, metadata and export revision |

Every bulk item is compared with the baseline wire representation, including
session metadata and messages. Each subject starts its own pagination traversal
without borrowing the other's snapshot; no writes occur between any GETs.
`total=3` exposes the global retained-session count, including the one foreign
private record; each subject has only two readable per-session controls.
Offsets and completion likewise describe all three records. This demonstrates
count inclusion alongside content disclosure, not a separate count-only attack.

## Reproduce and checks actually run

From the repository root:

```powershell
go test ./cmd/createcode -run '^(TestBulkExportTwoSubjectDisclosureReproduction|TestBulkExportPagesIncludeArchivedAndTrashedSessions|TestBulkExportRequiresSnapshotForContinuation|TestBulkExportRejectsContinuationAfterSessionMutation|TestScopeEnforcement)$' -count=1 -v -timeout=120s
```

Final run: PASS, exit 0, package time 3.050s. All five named tests ran and passed.
The new reproduction took 0.31s. Its four log entries record each subject/limit
combination and foreign disclosure; the final entry records authentication,
per-session controls and preservation. Existing paging/archive/trash, snapshot
requirement, mutation-invalidates-snapshot and scope controls passed.

`git diff --check` exited 0. `git diff --no-index --check -- NUL <file>` for
each new file exited 1 (new-file differences), with line-ending warnings only
and no whitespace-error diagnostics.

During construction, earlier runs failed on test assumptions: store empty slices
versus omitted JSON fields, the 404 reflecting the supplied ID, and the creation
response omitting title. The final test normalizes only the wire comparison,
checks stored content rather than reflected input on denials, and explicitly
seeds/asserts titles. These were test corrections, not product fixes.

The test intentionally expects the observed disclosure and passes when it is
reproduced. **PASS is not authorization acceptance.** Acceptance still requires
foreign private content to be absent or explicitly denied, usable authorized and
shared controls, and pagination/count metadata computed over the allowed set.
A future fix must replace the disclosure expectations with privacy assertions;
filtering after pagination is not established as acceptable by this evidence.

## Limits and scope

Only the new test file and this report were added. No full-suite, race, browser,
native, hosted-CI or production run was performed. Preservation covers fixture
session/message export data and revision, not all database tables or filesystem
bytes. Archive/trash behavior is covered by the existing focused control, not
new two-subject archive/trash fixtures. No model, paid API, real credential or
user data was used. No bulk import, destructive action, completed audit rerun,
interrupted POST-replay inventory, S19–S22 work, merge, release, unrelated PR or
autonomy/release ledger change was performed. Authorization remediation and the
broader acceptance gaps remain outside this evidence-only task.
