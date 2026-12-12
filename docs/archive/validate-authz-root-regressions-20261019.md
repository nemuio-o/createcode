# Combined authorization backend regression validation

Task: `validate-authz-root-regressions-20261019`.

Validated the existing combined authorization working tree on 2026-10-19 with
Go 1.27.0, Windows/amd64, from the repository root. HEAD was
`b20df778e4565e5f66d5ad742d9c3509afe233cf`; results apply to the working tree,
including its existing tracked changes and untracked authorization tests,
not to HEAD alone. No AGENTS.md was found in the repository or checked ancestor
directories. Existing audit records were read before validation.

Commands actually run:

| Command | Result |
| --- | --- |
| `go test ./... -count=1 -timeout=360s` | PASS, exit 0; all 39 reported packages passed. |
| `go vet ./...` | PASS, exit 0; no output. |
| `go build ./...` | PASS, exit 0; no output. |
| `git diff --check` | PASS, exit 0; LF-to-CRLF warnings only, no whitespace errors. |

Selected test package durations: `cmd/createcode` 170.164s,
`internal/session` 57.984s, `internal/gitops` 35.477s,
`internal/tool` 22.258s, `internal/worktree` 19.885s,
`internal/run` 13.641s, `internal/browser` 11.015s, and `ui` 6.031s.
The test command disabled result caching with `-count=1`. The four checks
were launched concurrently. No test, vet, build, or whitespace failure was
observed, so no disposable reproduction or baseline comparison was necessary
and no fix is proposed. This does not establish that all pre-existing defects
are absent.

Only `docs/archive/validate-authz-root-regressions-20261019.md` was added by this task.
No implementation or test files were edited. Existing modifications to
`cmd/createcode/serve.go`, `cmd/createcode/serve_lifecycle.go`,
`cmd/createcode/serve_worktree_crud_test.go`,
`cmd/createcode/workspace_authorization.go`, the autonomy records, and the
autonomy scripts were preserved. Existing untracked isolate/collection
authorization tests and their audit records were also preserved.

Limitations and remaining risks:

- These commands cover the root Go module. `desktop/go.mod` is a separate
  module, and GOWORK was empty; desktop/native validation was not performed.
- No browser acceptance, native acceptance, deployment, external-service
  integration, or paid API validation is claimed. Passing the `internal/browser`
  and `ui` Go package tests does not establish browser acceptance.
- No race-detector run was performed in this task. Broader Go regression success
  does not prove adversarial filesystem/concurrency safety or remove the existing
  authorization semantics and limitations described in the prior audit records.
- Release blockers remain open. No real user data or credentials were used for
  investigation, and no merge, release, unrelated PR changes, or S19–S22 work
  was performed.
