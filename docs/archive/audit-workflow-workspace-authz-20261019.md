# Workflow workspace authorization audit

Task: audit-workflow-workspace-authz-20261019

Inspected repository instructions (no applicable AGENTS.md found), workflow handlers, ownership helper, idempotency middleware, workflow CLI/storage tests, and existing lifecycle/authorization coverage. The worktree already contained unrelated modifications, including changes to serve.go and serve_lifecycle.go; these were preserved.

## Evidence and correction

Disposable SQLite/test-server fixtures, synthetic API tokens, temporary sessions owned by subject `owner`, and t.Chdir into disposable workspace roots were used. No real user data, credentials, paid APIs, or workflow shell steps were used. All new run requests specify dry_run=true.

Before correction, `go test ./cmd/createcode -run '^TestWorkflowWorkspaceAuthorization$' -count=1` failed: list, detail, and dry-run returned 200 with private fixture names/steps to another subject and the fallback administrator, and with missing/wrong session IDs. Reusing an owner's dry-run idempotency key also disclosed the cached steps to another subject and requests with missing/wrong session IDs.

Added existing requireWorkspaceSession checks before workflow list/detail reads and workflow run loading. The checks use the actual process cwd and query sessionID; query cwd cannot substitute an ordinary path. Added the same check before idempotency lookup for workflow run POSTs. The existing ownership contract supplies 403 for a foreign authenticated subject and 409 for missing/wrong session association. No new ownership policy was introduced.

Files changed for this task:

- cmd/createcode/serve_lifecycle.go: three workflow ownership checks.
- cmd/createcode/serve.go: workflow run authorization before cached replay.
- cmd/createcode/serve_workflow_authz_test.go: HTTP regression matrix.
- docs/archive/audit-workflow-workspace-authz-20261019.md: this evidence.

## Validation

- New regression failed before and passed after the fix.
- `go test ./cmd/createcode -run '^(TestWorkflowWorkspaceAuthorization|TestWorkflowEndpoints|TestWorkflowWriteRunRequiresAdmin|TestWorkflowCmdSaveListShowRm|TestWorkflowCmdRunDryRun|TestWorkflowCmdRunRequiresYes|TestWorkflowCmdSaveDashSeparator|TestWorkflowCmdRunEmptySteps|TestWorkflowCmdErrors)$' -count=1`: PASS (final run 2.724s).
- `go test ./internal/workflow -count=1`: PASS (0.572s).
- `git diff --check`: PASS; Git emitted line-ending conversion warnings on existing tracked modifications.

The matrix verifies owner success; foreign and fallback-admin denial; missing/wrong session denial; unauthenticated 401; keyed owner repeat success and foreign/missing/wrong session replay denial; ordinary-workspace compatibility; and absence of fixture names/steps in denied bodies. The query cwd always points to an ordinary fixture while the actual process cwd controls access.

## Limits and remaining risks

Focused Windows/local HTTP validation only. No browser/native acceptance, full suite, release-blocker closure, merge, release, or S19–S22 work. Existing tests that execute workflow shell steps were deliberately excluded. Workflow save/delete ownership, dynamic process-cwd changes between cache creation and replay, ownership lifecycle changes, and path aliases were not audited by this task. Existing authorization helper behavior and pre-existing local changes remain dependencies; successful ordinary-workspace access remains intentional under that contract.
