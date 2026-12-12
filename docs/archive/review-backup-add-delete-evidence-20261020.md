# Backup addition/deletion evidence review

Task: `review-backup-add-delete-evidence-20261020`.

Disposition: no concrete defect found in the full current test or the bounded
host-evidence claims. No product acceptance or release-blocker closure follows.
Independent Reviewer and Director decisions remain outside this Developer review.

## Inspection and preservation

Read the complete current `cmd/createcode/serve_backup_diff_indeterminate_test.go`
and `docs/archive/verify-backup-indeterminate-diff-boundary-20261020.md`, the documented
prior modified-file scope and addition/deletion handoff, and the relevant current
DiffContains, classifier and HTTP authorization implementations. No AGENTS.md was
found in repository/ancestor locations or the hidden-file repository search.
The host status is the pre-existing dirty baseline. The test is untracked;
this review does not infer a HEAD baseline or exact patch attribution.

Only this review document was added. No Git commands or tests were run. Existing
test/evidence artifacts, product code, operational STATE/EVENTS, credentials,
unrelated changes and release blockers were preserved.

## Full matrix

Each row applies separately to invalid-page SQLite, invalid-schema SQLite and
unrelated SQLite: all 12 fixture-side combinations are present.

| Fixture side | Baseline and target | Diff configurations per fixture |
| --- | --- | --- |
| base | Fixture replaced by ordinary text | working and single-parent committed |
| target | Ordinary text replaced by fixture | working and single-parent committed |
| addition | Attributes-only baseline; fixture added in second commit | single-parent committed only |
| deletion | Tracked fixture removed, then deletion committed | working and single-parent committed |

This yields 21 diff configurations, 21 direct DiffContains checks and 63 HTTP
actor requests. The prior six base/target combinations account for 12
configurations and 36 requests; the extension adds nine configurations and 27
requests. Addition deliberately excludes the untracked working-file case.
Every committed case has a baseline parent, including addition and deletion.

Fixture classification is asserted before each side matrix. Invalid page size
is constructed by changing header bytes 16/17 to an invalid value; malformed
schema retains the SQLite header and synthetic private marker. Both must classify
Indeterminate and retain that marker. The readable unrelated database has
sessions/messages tables with insufficient backup columns and must classify
Unrelated. Direct DiffContains requires the protected result with no error.
Base cases exercise old-blob detection, target/addition new-blob detection, and
deletion old-blob detection without requiring a remaining worktree file.

For each protected configuration, source-session owner and foreign reader require
403 and absence of the private marker, SQLite header and complete fixture bytes.
Admin requires 200 with the marker. Unrelated SQLite requires 200 and its ordinary
marker for all three actors. Forced text attributes and positive visibility
controls make the fixtures disclosure-capable. HTTP calls traverse the real
handler using synthetic tokens and in-process recorders. The owner owns the
source session, not the disposable workspace; this does not establish workspace
ownership authorization. Git setup in the test targets disposable repositories.

After each three-actor batch, deleted artifacts must remain absent, other
artifacts must equal target bytes, and attributes must remain byte-identical.
These are worktree checks, not source-store, index, history, permissions or whole
repository immutability assertions. Denial checks cover the listed byte strings,
not every possible partial or encoded disclosure; success checks require a marker,
not an exact diff or response schema. No injected inspection-error branch is tested.

## Host evidence assessment

The evidence document records the final extension command:

```powershell
go test -buildvcs=false ./cmd/createcode -run '^(TestBackupIndeterminateDiffBoundary|TestDatabaseBackupGitDiffAuthorization|TestBackupClassifierFailureProbes)$' -count=1 -v -timeout=300s
```

It reports PASS, exit 0, package 28.223s and all 12 fixture-side combinations.
That report is consistent with the current loop and assertions. If executed
against this source as reported, PASS establishes the bounded assertions above
and the selected existing authorization/classifier tests. The earlier 17.536s
host run covers the prior six-case scope only. Initial pending-execution and
modified-only statements are chronological history superseded by the appended
extension update, not descriptions of the current full source.

This review did not execute or independently reproduce either run. The supplied
materials contain a summarized host result, not a raw verbose transcript, tested
file hashes or an exact tested snapshot identity. Consequently byte identity and
individual execution lines cannot be independently established here. The reported
Director harness PASS concerns untracked evidence capture, not product behavior.
The separately requested internal/gitops package command has no reported result
in the reviewed evidence; do not infer that it passed. The earlier reported
diff whitespace check is not execution evidence for the extended matrix.

Staged-only changes, renames, root/merge commits, inspection/response races,
external diff settings, alternate/transformed headers and native/browser paths
remain unverified. No fresh tests, full suite, race, vet, hosted CI or Wails
checks were run in this role. All existing authorization, Windows/native and
other release blockers remain open. No paid APIs, real user data, commits,
pushes, merges, releases or unrelated PR actions were used.
