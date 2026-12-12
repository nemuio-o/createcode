export type WorktreeEntry = {
  path: string;
  branch: string;
  detached: boolean;
  current: boolean;
  status_available?: boolean;
  changed_files?: number;
  staged_files?: number;
  unstaged_files?: number;
  untracked_files?: number;
  conflict_files?: number;
};

const MANAGED = "/.createcode/worktrees/";

const normalizePath = (path: string) =>
  path.replace(/\\/g, "/").replace(/\/+$/, "").toLowerCase();

export function sameWorktreePath(left: string, right: string): boolean {
  return !!left && !!right && normalizePath(left) === normalizePath(right);
}

export function managedWorktreeName(path: string): string {
  const value = path.replace(/\\/g, "/").replace(/\/+$/, "");
  const at = value.toLowerCase().lastIndexOf(MANAGED);
  if (at < 0) return "";
  const rest = value.slice(at + MANAGED.length);
  return rest.includes("/") ? "" : rest;
}

export function mainWorktreePath(entries: WorktreeEntry[], fallback: string): string {
  return entries[0]?.path || fallback;
}

export function removableWorktrees(entries: WorktreeEntry[]): WorktreeEntry[] {
  return entries.filter(
    (entry) => !entry.current && managedWorktreeName(entry.path) !== "",
  );
}

export type WorktreeNameProblem = "" | "chars" | "dot";

export function worktreeNameProblem(name: string): WorktreeNameProblem {
  if (!name) return "";
  if (/[\\/: ]/.test(name)) return "chars";
  if (name.startsWith(".")) return "dot";
  return "";
}

export function worktreeStatusLabel(entry: WorktreeEntry): string {
  if (!entry.status_available) return "";
  const parts: string[] = [];
  if (entry.conflict_files) parts.push(`${entry.conflict_files} conflicts`);
  if (entry.changed_files) parts.push(`${entry.changed_files} changed`);
  if (entry.untracked_files) parts.push(`${entry.untracked_files} untracked`);
  return parts.join(" · ");
}

