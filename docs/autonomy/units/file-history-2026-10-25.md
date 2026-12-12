# File history (per-path rewind)

Date: 2026-10-25 / Branch: `unit/filehist` / Base: `origin/master` (`f181bc2`)

## Goal

Expose the file snapshots already recorded by the agent as a per-path history that
can be inspected and restored, without adding a second storage mechanism.

## Changed files

- `internal/checkpoint/checkpoint.go`
  - Extended the existing `checkpoints` table with optional `run_id` and
    `operation` columns. Existing databases are upgraded with
    `migrate.AddColumn`; old rows keep empty metadata.
  - Added `SaveOp` / `SaveVersion` so callers can record which run and tool
    operation produced a snapshot. `Save` / `SaveAt` remain unchanged.
  - Added a path index for history queries.
- `internal/checkpoint/history.go` (new)
  - `History` lists one path's snapshots newest first, optionally filtered by
    session and limited. It reports time, session, run, size, SHA-256, operation,
    existence, binary flag, and line +/- statistics.
  - Diffs compare a snapshot with the next snapshot (or the current file for the
    newest snapshot). Binary files (NUL in the first 8 KiB) report size only.
  - `Restore` previews or applies a snapshot. It first saves the current content
    as a new checkpoint, then writes atomically through `os.Root`
    (temporary file in the same directory, then rename). Restoring a snapshot
    that did not exist deletes the file.
  - Paths are validated with `filepath.IsLocal` and all reads/writes go through
    `os.OpenRoot`, so traversal, absolute paths, and symlink escapes outside the
    workspace are rejected.
- `internal/tool/workspace.go`
  - Added `SetBeforeWriteOp` while keeping `SetBeforeWrite` for existing callers.
  - The default operation is `write`; `write`, `edit`, and `replace`/`refactor`/
    `notebook` pass their operation explicitly.
  - Checkpoint paths outside the workspace root are ignored, matching the
    workspace confinement rule for extra roots.
- `internal/tool/move.go`
  - File moves now checkpoint the source as `delete` and the destination as
    `write` (including a missing destination), so a move can be undone by file
    history.
- `cmd/createcode/history.go` (new)
  - `createcode history <path> [--session ID] [--limit N] [--json]`
  - `createcode history <path> --restore <index|hash> [--yes]`
  - Without `--yes` it prints the current-to-target diff and changes nothing.
  - The workspace path is resolved with `tool.Workspace.Resolve`; absolute paths
    are accepted only when they stay inside the workspace root.
- `cmd/createcode/serve_file_history.go` (new)
  - `GET /api/v1/files/history?path=&session=&limit=` returns the same versions
    as JSON. It is read-only and uses the existing workspace/session guard.
- `cmd/createcode/main.go`, `cmd/createcode/serve.go`
  - Registered the CLI command and the route.
  - Checkpoint hooks now pass the current run ID and tool operation.
- `internal/apiroutes/routes.go`, `docs/openapi.json`
  - Added the route and `FileHistoryItem` / `FileHistoryResponse` schemas.
- Tests: `internal/checkpoint/history_test.go`,
  `cmd/createcode/history_test.go`, `cmd/createcode/serve_file_history_test.go`.

## Reuse of stored data

No new snapshot store was created. History reads the `checkpoints` table that the
agent already fills before every physical write:

- The first row for a path in a session is the pre-session content; later rows
  are the content before each subsequent write.
- An entry is therefore a restorable snapshot. Its diff is the change the
  associated operation made (snapshot to next snapshot, or to the current file
  for the newest entry).
- Restore saves the current content through the same table first, so the restore
  appears as a new version and can itself be restored.
- Existing rows have no `run_id` / `operation`; they display as `write` with no
  run ID.

## Verification

- `gofmt -l <changed Go files>`: no output
- `go vet ./...`: no output (exit 0)
- `go build ./...`: no output (exit 0)
- `go test ./internal/checkpoint -count=1`: ok
- `go test ./internal/tool -count=1`: ok (includes move source/destination metadata)
- `go test ./cmd/createcode -run 'TestHistoryCmd|TestFilesHistoryEndpoint|TestOpenAPI|TestRouteTable|TestServeRewind|TestCheckpoint' -count=1 -timeout=1800s`: ok
- `go test ./cmd/createcode -count=1 -timeout=1800s`: ok (481.012s)
- New files checked for BOM/CRLF: none

Covered cases: newest-first ordering, session filtering, limit, diff statistics,
binary files, empty history, restore preview without `--yes` not changing the
file, restore followed by undo, deletion of a snapshot that did not exist, and
path-escape rejection in both the package and the CLI.

## Remaining constraints

- Checkpoints store the content *before* a write. A history entry is a snapshot
  at that moment, not an "after" revision.
- `run_id` and `operation` are only populated for checkpoints written after this
  change; older rows show `write` and no run.
- There is no general delete tool. `move` checkpoints file sources as `delete`
  and destinations as `write`; directory moves are not tracked per file. A
  `delete` operation can also be stored through `SaveOp`.
- Restore is limited to the CLI; the HTTP endpoint is read-only.
- The undo checkpoint is attributed to the restored version's session.
- Diff statistics use a line multiset rather than a minimal edit script, and
  binary detection is NUL-based.
