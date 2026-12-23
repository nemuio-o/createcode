import { useEffect, useState } from "react";
import { json, query } from "../../../api";

export type GitFile = { Path: string; OrigPath?: string; Index: number; Worktree: number };

export type GitLineStat = { Path: string; Added: number | null; Deleted: number | null };
export type GitLines = { stats: GitLineStat[]; truncated: boolean };
export type GitSummary =
  | { state: "loading" }
  | { state: "ready"; branch: string; files: GitFile[]; lines?: GitLines; fetchedAt?: number }
  | { state: "not-git" }
  | { state: "failed"; message: string };

export function projectKey(path: string) {
  return path.trim().replace(/\\/g, "/").replace(/\/+$/, "").toLowerCase();
}

export function uniqueByFolder<T extends { path: string }>(items: readonly T[]) {
  const seen = new Set<string>();
  return items.filter((item) => {
    const key = projectKey(item.path);
    if (!key || seen.has(key)) return false;
    seen.add(key);
    return true;
  });
}

export function changeMark(file: GitFile) {
  const code = String.fromCharCode(file.Index) + String.fromCharCode(file.Worktree);
  if (code === "??") return "U";
  if (["DD", "AU", "UD", "UA", "DU", "AA", "UU"].includes(code)) return "!";
  const own = code.replace(/[ .]/g, "");
  return own[0] || "M";
}

export function middlePath(path: string, max = 40) {
  const clean = path.replace(/\\/g, "/");
  if (clean.length <= max) return clean;
  const parts = clean.split("/");
  const last = parts.at(-1) || clean;
  if (last.length + 4 >= max || parts.length < 2) return "…" + clean.slice(-(max - 1));
  return `${parts[0]}/…/${last}`.length <= max ? `${parts[0]}/…/${last}` : `…/${last}`;
}

const MAX_PROJECTS = 12;

type StatusReply = { Branch: string; Files: GitFile[] | null; LineStats?: GitLineStat[] | null; LineStatsAvailable?: boolean; LineStatsTruncated?: boolean };

function readStatus(path: string, sessionID: string, withLines: boolean, signal: AbortSignal): Promise<GitSummary> {
  return json<StatusReply>("/git/status" + query({ cwd: path, ...(sessionID ? { sessionID } : {}), ...(withLines ? { includeLineStats: "true" } : {}) }), "GET", undefined, undefined, signal)
    .then((value): GitSummary => ({
      state: "ready", branch: value?.Branch || "", files: value?.Files || [],
      lines: withLines && value?.LineStatsAvailable ? { stats: value.LineStats || [], truncated: !!value.LineStatsTruncated } : undefined,
      fetchedAt: Date.now(),
    }));
}

/** `sessionID`: the thread the folder belongs to. The folder of a temporary thread is read only for that thread. */
export function useGitSummaries(paths: readonly string[], refreshKey: number, linesFor?: string | readonly string[], sessionID = "") {
  const [summaries, setSummaries] = useState<Record<string, GitSummary>>({});
  const wanted = paths.slice(0, MAX_PROJECTS);
  const linesKeys = (typeof linesFor === "string" ? [linesFor] : linesFor ?? []).filter(Boolean).map(projectKey);
  const linesKey = [...new Set(linesKeys)].sort().join(",");
  const signature = wanted.map(projectKey).join("|") + "#" + linesKey + "#" + sessionID;
  useEffect(() => {
    const controller = new AbortController();
    let current = true;
    // Keep the last value while reading again (no flash to loading on refresh); a folder that now needs line counts starts loading.
    setSummaries((all) => Object.fromEntries(wanted.map((path) => {
      const key = projectKey(path);
      const old = all[key];
      const keep = old && old.state !== "loading" && !(old.state === "ready" && !old.lines && linesKeys.includes(key));
      return [key, keep ? old : { state: "loading" } as GitSummary];
    })));
    for (const path of wanted) {
      const withLines = linesKeys.includes(projectKey(path));
      void (withLines ? readStatus(path, sessionID, true, controller.signal).catch((reason) => /not a git repository/i.test(String(reason instanceof Error ? reason.message : reason)) ? Promise.reject(reason) : readStatus(path, sessionID, false, controller.signal)) : readStatus(path, sessionID, false, controller.signal))
        .catch((reason): GitSummary => {
          const message = reason instanceof Error ? reason.message : String(reason);
          return /not a git repository/i.test(message) ? { state: "not-git" } : { state: "failed", message };
        })
        .then((summary) => { if (current) setSummaries((all) => ({ ...all, [projectKey(path)]: summary })); });
    }
    return () => { current = false; controller.abort(); };
    // eslint-disable-next-line react-hooks/exhaustive-deps -- the signature stands for the list of folders
  }, [signature, refreshKey]);
  return summaries;
}

