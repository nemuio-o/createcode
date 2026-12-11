# Backup classifier failure probes

Task: `probe-backup-classifier-failure-cases-20261020`. Developer findings,
pending independent review; no remediation or release acceptance claimed.

Inspected the current classifier in `internal/session/export.go`, its existing
`TestIsDatabaseBackupContent` coverage, shared backup guard and filesystem
handler, backup authorization fixtures, and the existing backup audit,
verification and host-snapshot review reports. Also inspected local autonomy
STATE, ROADMAP and S0–S18 SURFACE_AUDIT. No AGENTS.md was found in the repository
or its ancestors. Used the supplied host Git snapshot as the record of existing
dirty files. No Git command was run.

## Reproduction

Added only `cmd/createcode/serve_backup_classifier_probe_test.go` and this report.
Product code and all pre-existing dirty files remain unchanged.
`TestBackupClassifierFailureProbes` is deliberately a characterization test:
PASS means the described behavior reproduced, including unsafe allowance.

The test creates a disposable Store, a temporary session owned by the invented
subject `synthetic-owner`, and a synthetic message. Each subtest creates a fresh
backup and modifies only that disposable copy. It calls the real shared guard
and `handleFS` directly using `httptest.NewRequest`/`NewRecorder`, with an injected
authenticated `synthetic-other` subject having only `read` scope. No server,
listener, Git repository, network request or real credential is involved.

| Fixture change | Deserialize | Subsequent retained-row SQL | Classifier | Guard / filesystem handler |
| --- | --- | --- | --- | --- |
| Add unused sessions column | succeeds | title/message readable | true | denies / 403, no message marker |
| Rename sessions.title to TITLE | succeeds | title/message readable with original lowercase SQL | false | allows / 200, exact fixture bytes |
| Drop temporary_session_operations | succeeds | title/message readable | false | allows / 200, exact fixture bytes |
| Add syntactically invalid unrelated view via writable_schema | succeeds | malformed schema error (11) | false | allows / 200, exact fixture bytes |
| Set header page-size bytes 16–17 to 0,3 | succeeds | file is not a database (26) | false | allows / 200, exact fixture bytes |

Every fixture retains the synthetic message in its raw bytes. The first two
schema variations that pass the guard also retain directly queryable session
content. The malformed fixtures establish byte disclosure, not normal SQL
readability or a repaired-database recovery claim. No fixture triggered an
actual Deserialize error: the driver accepted those bytes and failed later.
Other deserialization, connection, scan, cancellation and resource-exhaustion
failure branches remain untested.

This establishes an authorization-relevant classifier bypass in the direct
filesystem handler for transformed backup copies. A case-only column rename
preserves SQLite lookup semantics but defeats the classifier's case-sensitive
Go map. Requiring the operation table also misses copies retaining session and
message content after that table is removed. The caller converts inspection
failure into permission to return raw bytes. An added unrelated column alone
does not defeat classification.

Prerequisite: a modified copy must already be present in a workspace readable
by the requester. These probes do not establish how an attacker without prior
access to the backup could create that copy, nor a bypass for an untouched
Store.Backup artifact. They exercise authenticated context and the actual
handler, not authentication/scope middleware or the full HTTP route stack.
They do not exercise other consumers of the shared guard. The source export
and source temporary-session owner are checked unchanged after all probes;
byte-for-byte source database preservation is not claimed.

## Fresh sandbox execution

```powershell
go test -buildvcs=false ./cmd/createcode -run '^TestBackupClassifierFailureProbes$' -count=1 -v -timeout=180s
```

Final result: PASS, exit 0, package 2.101s; test 0.35s, all five subtests passed.
PASS here confirms the characterized allowances, not authorization safety.
The final run includes source export/owner preservation and direct filesystem
response assertions. Earlier iterations of this new
probe ran successfully while adding filesystem assertions and foreign ownership;
they are not independent validation of the final file. No completed baseline
test was repeated. No loopback-dependent test, Git command, broad suite, race
run, vet, build, hosted CI or packaged/native test was run. VCS stamping was
disabled explicitly. Existing host results in the earlier reports are recorded
host evidence only and are not fresh evidence from this task.

## Independent review handoff

No product change was made in this investigation. A casing fix alone would
leave the reproduced query-error and missing-table cases open. A general policy
for unreadable SQLite and recognizable partial session schemas needs independent
review because broad denial may reject unrelated project SQLite files that the
existing tests intentionally allow. Keep the probes labeled as characterization
until the policy and corresponding desired-behavior assertions are selected.

The backup-content boundary is not closed. Preserve all existing S0–S18 release
blockers, including the recorded Windows/native acceptance and hosted CI gaps.
No STATE/EVENTS update, merge, release, external message, paid API, credential
access or real user data access occurred. This report is submitted for the
orchestrator's independent Reviewer; it does not assert reviewer approval or
select a subsequent task.
