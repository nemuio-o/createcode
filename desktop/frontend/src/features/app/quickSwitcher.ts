import type { Project } from "../../api";
import { dedupeProjects, sessionProjectLabel } from "../conversation/projectLabel";

export type SwitchItem = {
  kind: "session" | "project";
  id: string;

  title: string;

  detail: string;

  label: string;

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

export function folderName(path: string): string {
  const trimmed = path.replace(/[\\/]+$/, "");
  return trimmed.split(/[\\/]/).pop() || trimmed;
}

const byRecent = <T extends { updated: number }>(left: T, right: T) => right.updated - left.updated;

export function switchItems(sessions: SwitchSession[], projects: SwitchProject[], associations: Record<string, string> = {}, t: (en: string, ja: string) => string = (en) => en): SwitchItem[] {
  const sessionItems: SwitchItem[] = [];
  for (const session of sessions) {
    if (session.archived) continue;
    sessionItems.push({
      kind: "session",
      id: session.id,
      title: session.title || "",
      detail: session.cwd || "",
      label: sessionProjectLabel(session.cwd || "", associations[session.id] || "", projects as Project[], t),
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

export function waitingFirst(items: SwitchItem[], isWaiting: (item: SwitchItem) => boolean): SwitchItem[] {
  const waiting = items.filter((item) => item.kind === "session" && isWaiting(item));
  if (!waiting.length) return items;
  return [...waiting, ...items.filter((item) => !waiting.includes(item))];
}

