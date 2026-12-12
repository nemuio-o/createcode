# audit-authz-path-aliases-20261019

Audited the current working tree on Windows/amd64 with Go 1.27.0 using disposable local fixtures. No reproducible cross-subject authorization bypass was demonstrated; no production code was changed. Existing unrelated working-tree changes were preserved. No AGENTS.md was found in the repository or its checked parent locations.

Existing coverage inspected first: `TestTemporaryWorkspaceOwnerMatchesPathAliases`, `TestTemporaryWorkspaceOwnerRecognizesOnlyResolvedDescendants`, and `TestTemporaryWorkspaceAPIsRequireSessionAndSubjectOwnership`. The store tests already cover dot/case aliases, containment boundaries, resolved descendants, and directory links. The API test covers canonical filesystem reads and other guarded operations. Inspected `TemporaryWorkspaceOwner`, `resolveWorkspacePath`, Windows handle-based resolution, `IsTemporaryWorkspaceRoot`, `requireWorkspaceSession`, and `handleFS`.

Added `cmd/createcode/serve_path_alias_authz_windows_test.go`. It exercises the actual handler/authentication stack through a loopback httptest server and GET /api/v1/fs. Each request uses a fixture owner or foreign subject and the correct, missing, or wrong session ID. Fixture tokens and file contents are invented; no real credentials, user directories, or external APIs are involved.

Root forms tested: canonical, uppercase, forward slashes, dot component, child/parent traversal, trailing separator, extended drive prefix, device drive prefix, trailing dot, trailing space, distinct Windows short name, and junction. Short-name and junction cases both ran without skips. The endpoint trims surrounding cwd whitespace, so the trailing-space root case also tests that preprocessing; descendant cases retain that space inside the path.

For the ten fixed root forms, tested root marker reads, child marker reads from the root, and marker reads with child as cwd. Short-name and junction forms test child reads from the root and child as cwd. All 204 HTTP requests met expectations: owner plus correct session at a root alias returned 200 with fixture contents; foreign plus correct session at a root alias returned 403; missing/wrong sessions returned 409. Descendant cwd returned 409 for both subjects, preserving the existing root-only ownership contract. Every denied response was checked for absence of the private fixture marker. Direct ownership lookup was also checked for every tested cwd, including descendants.

Commands run and results:

- `go test ./internal/session -run '^TestTemporaryWorkspaceOwner' -count=1 -v`: PASS, both existing tests, 2.615s package time.
- `go test ./cmd/createcode -run '^TestTemporaryWorkspacePathAliasAuthorization$' -count=1 -v`: PASS, all 12 alias subtests, no skips, 3.349s package time (final run with junction).
- `go test ./cmd/createcode -run '^TestTemporaryWorkspaceAPIsRequireSessionAndSubjectOwnership$' -count=1`: PASS, 6.898s package time.
- `gofmt -w cmd/createcode/serve_path_alias_authz_windows_test.go`: completed.

Limitations and remaining risks: evidence applies to this Windows host and current working tree, including pre-existing authorization changes; it does not independently validate clean HEAD. This is a focused endpoint audit, not proof against all path spellings or filesystem races. UNC/network shares, volume GUID aliases, other filesystems/OSes, concurrent reparse-point replacement, hard links, and every guarded endpoint were not exhaustively exercised. The Windows-only test explicitly skips short names/junctions if unavailable on a future host. No failing-before/passing-after fix was warranted because no bypass reproduced. No browser/native acceptance was performed, release blockers were not closed, and no merge, release, paid API, unrelated PR, or S19-S22 work was performed.
