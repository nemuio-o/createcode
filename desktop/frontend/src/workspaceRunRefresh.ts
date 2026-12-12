export type WorkspaceRunSnapshot = {
  ID: string;
  CWD: string;
  Status: string;
};

export type WorkspaceRunRefreshCursor = {
  scope: string;
  statuses: Map<string, string>;
};

export function observeWorkspaceRuns(
  previous: WorkspaceRunRefreshCursor | undefined,
  server: string,
  cwd: string,
  runs: readonly WorkspaceRunSnapshot[],
): { cursor: WorkspaceRunRefreshCursor; refresh: boolean } {
  const scope = JSON.stringify([server, cwd]);
  const statuses = new Map(
    runs.filter((run) => run.CWD === cwd).map((run) => [run.ID, run.Status]),
  );
  const isActive = (status: string) => ["pending", "running", "queued"].includes(status);
  let refresh = false;

  if (previous?.scope === scope) {
    for (const [id, status] of statuses) {
      const before = previous.statuses.get(id);
      if ((before === undefined && !isActive(status)) || (before !== undefined && isActive(before) && !isActive(status))) {
        refresh = true;
        break;
      }
    }
    if (!refresh) {
      for (const [id, status] of previous.statuses) {
        if (isActive(status) && !statuses.has(id)) {
          refresh = true;
          break;
        }
      }
    }
  }

  return { cursor: { scope, statuses }, refresh };
}
