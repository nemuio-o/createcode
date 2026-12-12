import type { Run } from "../../api";

export function goalForLatestRun(runs: Run[]) {
  const latest = [...runs].sort((a, b) => b.UpdatedAt - a.UpdatedAt)[0];
  return latest?.Goal?.trim() ? latest.Goal : undefined;
}
