/**
 * Pure model for the Ctrl+K quick switcher. Sessions and projects become one
 * list; a query is matched as a case-insensitive subsequence against the title
 * and the folder path. Nothing here imports React or the app, so the ranking is
 * unit tested with plain Node.
 */
import { dedupeProjects, normalizePath } from "../conversation/projectLabel";
export type SwitchItem = {
  kind: "session" | "project";
  id: string;
  /** Session title, or the project's display name. */
  title: string;
  /** Folder path (session working folder or project root); also searched. */
  detail: string;
  /**
   * What the row shows beside the title: for a session, the name of its
   * project (the part that tells rows apart), for a project its folder. The
   * full path stays in `detail` for the tooltip and the search.
   */
  label: string;
  /** Last-used timestamp in ms; the empty query lists the freshest first. */
  updated: number;
};

export type SwitchSession = {
  id: string;
  title: string;
  cwd: string;
  archived?: boolean;
  updated_at?: number;
};

export type SwitchProject = {
  path: string;
  name: string;
  last_used?: number;
};

/** The last folder of a path ("C:\\work\\shop" -> "shop"). */
export function folderName(path: string): string {
  const trimmed = path.replace(/[\\/]+$/, "");
  return trimmed.split(/[\\/]/).pop() || trimmed;
}

const byRecent = <T extends { updated: number }>(left: T, right: T) => right.updated - left.updated;

/**
 * Builds the switchable list: open sessions (archived hidden) newest first,
 * then known projects by last use. Project titles fall back to the last folder
 * segment so an unnamed project is still recognisable.
 */
export function switchItems(sessions: SwitchSession[], projects: SwitchProject[]): SwitchItem[] {
  const sessionItems: SwitchItem[] = [];
  const projectNames = new Map(projects.filter((project) => project.name).map((project) => [normalizePath(project.path), project.name]));
  for (const session of sessions) {
    if (session.archived) continue;
    sessionItems.push({
      kind: "session",
      id: session.id,
      title: session.title || "",
      detail: session.cwd || "",
      label: session.cwd ? projectNames.get(normalizePath(session.cwd)) || folderName(session.cwd) : "",
      updated: session.updated_at || 0,
    });
  }
  const projectItems: SwitchItem[] = dedupeProjects(projects).map((project) => ({
    kind: "project",
    id: project.path,
    title: project.name || project.path.replace(/[\\/]+$/, "").split(/[\\/]/).pop() || project.path,
    detail: project.path,
    label: project.path,
    updated: project.last_used || 0,
  }));
  return [...sessionItems.sort(byRecent), ...projectItems.sort(byRecent)];
}

/**
 * A subsequence score where higher is better, or -1 when not every query
 * character appears in order. Adjacent matches and matches at a word start
 * score more; a plain substring or prefix bonus breaks ties.
 */
export function matchScore(text: string, query: string): number {
  if (!query) return 1;
  const haystack = text.toLowerCase();
  const needle = query.toLowerCase();
  let score = 0;
  let from = 0;
  let previous = -2;
  for (const character of needle) {
    const at = haystack.indexOf(character, from);
    if (at < 0) return -1;
    score += 1;
    if (at === previous + 1) score += 3;
    if (at === 0 || " /._-\\".includes(haystack[at - 1])) score += 2;
    previous = at;
    from = at + 1;
  }
  if (haystack.startsWith(needle)) score += 8;
  else if (haystack.includes(needle)) score += 4;
  return score - text.length / 200;
}

/**
 * Items matching the query, best first. Title hits rank above folder hits so a
 * folder match never scatters unrelated sessions above the obvious ones. An
 * empty query keeps the incoming (recent-first) order.
 */
export function rankItems(items: SwitchItem[], query: string, max = 50): SwitchItem[] {
  const needle = query.trim().toLowerCase();
  if (!needle) return items.slice(0, max);
  return items
    .map((item, index) => {
      const title = matchScore(item.title, needle);
      const folder = matchScore(item.detail, needle);
      const score = Math.max(title, folder >= 0 ? folder - 6 : -1);
      return { item, index, score };
    })
    .filter((entry) => entry.score >= 0)
    .sort((left, right) => right.score - left.score || left.index - right.index)
    .slice(0, max)
    .map((entry) => entry.item);
}

/**
 * Sessions waiting for the user's decision move to the top (keeping their
 * order); everything else keeps its place. Used for the empty query, so the
 * one jump that matters most is the first row.
 */
export function waitingFirst(items: SwitchItem[], isWaiting: (item: SwitchItem) => boolean): SwitchItem[] {
  const waiting = items.filter((item) => item.kind === "session" && isWaiting(item));
  if (!waiting.length) return items;
  return [...waiting, ...items.filter((item) => !waiting.includes(item))];
}
