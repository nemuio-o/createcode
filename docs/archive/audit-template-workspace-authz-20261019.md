# Template workspace authorization audit

Task: `audit-template-workspace-authz-20261019`.

Inspected repository status, template handlers, tasktpl lookup, existing template and workspace authorization coverage, and disposable server helpers before changes. No AGENTS.md was found in the repository (including hidden files) or checked ancestor directories. Existing TestTemplatesEndpoint only checks the collection response's items key; CLI/tasktpl coverage does not establish HTTP ownership enforcement.

Demonstrated bypass: both GET routes returned 200 to a second authenticated subject, and to authenticated requests with absent/wrong session IDs. Collection responses disclosed private template names; detail responses disclosed private template bodies. The failing regression printed only disposable fixture markers. No workflow shell execution was used.

Small fix: invoke the existing requireWorkspaceSession helper before reading templates, passing the same captured directory used by the read. Preserve existing directory selection: GET /api/v1/templates uses process cwd and ignores query cwd; GET /api/v1/templates/{name} uses query cwd or falls back to process cwd. No API directory-selection redesign is included.

Files changed by this task:
- cmd/createcode/serve.go: guard handleTemplate and reuse its checked root for Load.
- cmd/createcode/serve_lifecycle.go: guard handleTemplates using its process root.
- cmd/createcode/serve_template_authz_test.go: disposable HTTP regression matrix.
- docs/archive/audit-template-workspace-authz-20261019.md: this evidence record.

Fixtures use temporary SQLite storage, temporary workspaces, two independently seeded read/write API subjects, synthetic tokens, and a disposable CREATECODE_TEMPLATES directory to avoid reading real user templates. Tests cover both routes: owner 200 with expected marker; foreign subject 403; absent/wrong session 409; foreign absent-session 409; unauthenticated 401; omitted-cwd owner/foreign behavior; ordinary workspace access by the other subject without session. Explicit-cwd cases deliberately differ from process cwd in both directions. Denials assert absence of private template markers and the workspace path.

Executed checks on Windows:
- Before fix: go test ./cmd/createcode -run '^TestTemplateWorkspaceAuthorization$' -count=1 FAILED, with ten unauthorized 200 responses across the two routes.
- After fix: go test ./cmd/createcode -run 'Test(Template|TemporaryWorkspaceAPIsRequireSessionAndSubjectOwnership)' -count=1 PASSED (6.894s).
- go test ./internal/tasktpl -count=1 PASSED (0.475s).
- go test -race ./cmd/createcode -run '^TestTemplateWorkspaceAuthorization$' -count=1 PASSED (3.545s).
- git diff --check PASSED (exit 0; existing line-ending conversion warnings).

Limitations and remaining risks: no full repository suite, browser/native acceptance, deployment, or concurrent filesystem replacement testing. Existing helper ownership, path-alias, exact-root, legacy-owner, and unauthenticated-server semantics are reused. Symlinked template files and user-template environment paths are outside this bounded audit. The collection/detail cwd difference remains existing behavior. Pre-existing changes in both handler files and all other dirty/untracked files were preserved. No real user data, credentials, paid APIs, merge, release, unrelated PR work, S19–S22 changes, or release-blocker closure was performed or claimed.
