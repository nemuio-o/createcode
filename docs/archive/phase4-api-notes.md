# Phase 4 API notes for the desktop work pane

These endpoints already existed; this note records the request/response JSON the
work-pane tabs need, including the fixes made so they work for a session
workspace (the server used to read its own process directory). All endpoints
require the normal bearer token; the usual error body is RFC 9457
`application/problem+json` (`type`, `title`, `status`, `detail`).

Every endpoint that reads a workspace accepts `cwd` (the session/project folder)
and `sessionID` (used for temporary-workspace ownership checks). When `cwd` is
omitted the server uses its process directory, which is only correct for the
CLI, so the desktop must always pass `cwd`.

## Worktrees

### `GET /api/v1/worktrees?cwd=&sessionID=&includeAncestry=0|1`

List worktrees of the git repository containing `cwd`. The current worktree is
listed first; at most 50 entries are returned.

```json
{
  "items": [
    {
      "path": "C:/work/app",
      "branch": "main",
      "detached": false,
      "current": true,
      "status_available": true,
      "changed_files": 3,
      "staged_files": 1,
      "unstaged_files": 1,
      "untracked_files": 1,
      "conflict_files": 0
    }
  ],
  "truncated": false,
  "ancestry": null
}
```

`ancestry` is omitted unless `includeAncestry=1`, in which case it is the
`worktree.AncestryGraph` object. `status_*` counts are zero and
`status_available` is false when the per-worktree `git status` failed.

Errors: `400` invalid query or "not a git repository"; `409` worktree list or
ancestry could not be read.

### `POST /api/v1/worktrees`

Body `{"cwd": "...", "name": "...", "sessionID": "..."}`. `name` is required.
Creates a worktree managed by `worktree.Create`.

- `201` `{"name": "...", "path": "C:/.../worktree-path"}`
- `400` invalid body, missing name, or creation failed (detail is the git error)

### `DELETE /api/v1/worktrees/{name}?cwd=&sessionID=&force=0|1`

- `204` on success (empty body)
- `400` when removal fails; pass `force=1` to discard local changes

## GitHub

### `GET /api/v1/github?cwd=`

Reads only local git config; no network call.

```json
{"remote": "https://github.com/owner/repo.git", "branch": "main", "repo": "owner/repo"}
```

- `400` "no origin remote" when the workspace has no `origin`

### `GET /api/v1/github/prs?cwd=&repo=&state=&limit=`

`repo` is optional (defaults to the origin repository). `state` is passed to
`gh` (`open`, `closed`, `merged`, `all`); empty uses the `gh` default.
`limit` defaults to 20, maximum 100.

```json
{
  "items": [
    {
      "number": 42,
      "title": "Add work pane",
      "state": "OPEN",
      "url": "https://github.com/owner/repo/pull/42",
      "headRefName": "feature",
      "baseRefName": "main",
      "isDraft": false,
      "author": {"login": "octocat"},
      "createdAt": "2026-11-20T10:00:00Z",
      "closedAt": null,
      "mergedAt": null
    }
  ]
}
```

`?history=1&cwd=&limit=` returns merged/closed history instead:

```json
{"repo": "owner/repo", "items": [ /* PR objects */ ], "limit": 100, "truncated": false}
```

History errors: `400` missing/other workspace, no origin, invalid origin, or
repository mismatch with the origin. Both forms: `502` when `gh` fails.

### `GET /api/v1/github/runs?repo=owner/name&cwd=&branch=&limit=`

`repo` is **required**. `limit` defaults to 20, maximum 100.

```json
{
  "items": [
    {
      "databaseId": 123456,
      "workflowName": "CI",
      "status": "completed",
      "conclusion": "success",
      "headBranch": "main",
      "headSha": "abc123",
      "displayTitle": "Fix tests",
      "createdAt": "2026-11-20T10:00:00Z",
      "url": "https://github.com/owner/repo/actions/runs/123456"
    }
  ]
}
```

Errors: `400` missing `repo`; `502` when `gh` fails.

### `GET /api/v1/github/releases?cwd=&limit=100&tag=`

Uses the workspace origin repository. `limit` is capped at 100.

```json
{
  "repo": "owner/repo",
  "items": [
    {
      "isDraft": false,
      "isPrerelease": false,
      "name": "v1.2.0",
      "publishedAt": "2026-11-01T00:00:00Z",
      "tagName": "v1.2.0"
    }
  ],
  "limit": 100,
  "truncated": false
}
```

With one or more `tag=` parameters it returns release notes instead; `items`
then carry `body`, and `bodyTruncated` may be set.

Errors: `400` missing workspace or no/invalid GitHub origin; `502` when `gh`
fails.

## Templates

### `GET /api/v1/templates?cwd=&sessionID=`

Template names come from `<cwd>/.createcode/templates/*.md` and the user
template directory; the project directory wins on a name clash.

```json
{"items": ["review", "release"]}
```

Errors: `500` when a template directory cannot be read.

## Workflows

### `GET /api/v1/workflows?cwd=&sessionID=`

Workflow names from `<cwd>/.createcode/workflows/*.json`.

```json
{"items": ["build", "release"]}
```

### `POST /api/v1/workflows?cwd=&sessionID=`

Requires admin scope and an `Idempotency-Key` header.

Body:

```json
{"name": "release", "steps": ["npm test", "npm run build"]}
```

`name` must match `[A-Za-z0-9][A-Za-z0-9._-]*`; at least one step is required.

- `201` `{"name": "release"}`
- `400` invalid body, empty name/steps, or an invalid name
- `403` without admin scope

### `GET /api/v1/workflows/{name}?cwd=`

- `200` `{"name": "release", "steps": ["npm test", "npm run build"]}`
- `404` when the workflow does not exist
- `400` for an invalid name

### `DELETE /api/v1/workflows/{name}?cwd=`

Requires admin scope. `204` on success, `400` when removal fails.

Note: `POST /api/v1/workflows/{name}/run` still resolves the workflow from the
server's process directory and takes `sessionID` but not `cwd`; the work pane
should list and read workflows with `cwd` and only run them when the session
workspace is the server's directory (or use the session shell instead).

## Search check (added in this phase)

### `POST /api/v1/search/check`

Body `{"url": "http://host:8888"}` (optional). An empty `url` checks the
effective instance: `SEARXNG_URL` first, then the `searxngURL` setting.

The server requests `<url>/search?q=createcode&format=json` with an 8s timeout
through the shared network guard (self-hosted loopback/LAN instances are
allowed; redirects to non-http(s) targets are refused).

Always `200` with:

```json
{"ok": true, "status": 200, "results": 3, "message": "", "url": "http://host:8888"}
```

`ok=false` cases: invalid/non-http URL (`status` 0), unreachable (`status` 0),
HTTP 403 or another error status, or a non-JSON body. `message` explains what to
fix; for 403/HTML it points at enabling the `json` format in SearXNG's
`settings.yml`. Requires admin scope.
