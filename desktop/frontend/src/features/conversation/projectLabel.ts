import type { Project } from "../../api";
import { workspaceLabel } from "../app/threadTitle";

export type ProjectBreadcrumb =
  | { kind: "project"; projectName: string; subPath: string }
  | { kind: "other"; label: string; path: string };

export const normalizePath = (path: string) => path.replace(/\\/g, "/").replace(/\/+$/, "").toLowerCase();

export const pathSegments = (path: string): string[] => path.replace(/\\/g, "/").split("/").filter(Boolean);

export function lastSegments(path: string, count: number): string {
  return pathSegments(path).slice(-count).join("/");
}

export function sameDirectory(left: string, right: string): boolean {
  return normalizePath(left) === normalizePath(right);
}

export function dedupeProjects<T extends { path: string; name: string }>(projects: T[]): T[] {
  const positions = new Map<string, number>();
  const result: T[] = [];
  for (const project of projects) {
    const key = normalizePath(project.path);
    const position = positions.get(key);
    if (position === undefined) {
      positions.set(key, result.length);
      result.push(project);
    } else if (!result[position].name.trim() && project.name.trim()) {
      result[position] = project;
    }
  }
  return result;
}

function isInside(cwd: string, root: string): boolean {
  if (!cwd || !root) return false;
  const child = normalizePath(cwd);
  const parent = normalizePath(root);
  return child === parent || child.startsWith(`${parent}/`);
}

function deepest(projects: Project[]): Project | undefined {
  return [...projects].sort((left, right) => normalizePath(right.path).length - normalizePath(left.path).length)[0];
}

function relativeSubPath(cwd: string, root: string): string {
  const cwdSegments = pathSegments(cwd);
  const rootSegments = pathSegments(root);
  if (cwdSegments.length <= rootSegments.length) return "";
  for (let index = 0; index < rootSegments.length; index += 1) {
    if (cwdSegments[index].toLowerCase() !== rootSegments[index].toLowerCase()) return "";
  }
  return cwdSegments.slice(rootSegments.length).join("/");
}

function projectName(project: Project | undefined, path: string): string {
  return project?.name.trim() || lastSegments(path, 1) || path;
}

export function resolveSessionProject(cwd: string, association: string, projects: Project[]): string {
  const list = dedupeProjects(projects);
  const folder = cwd.trim();
  const associated = association.trim();

  if (associated) {
    const known = list.find((project) => sameDirectory(project.path, associated));
    return known ? known.path : associated;
  }

  const containing = list.filter((project) => isInside(folder, project.path));
  const named = containing.filter((project) => project.name.trim());
  return (deepest(named) || deepest(containing))?.path || "";
}

/** The name of the project a thread belongs to, or of its folder: the same words in every list. */
export function sessionProjectLabel(cwd: string, association: string, projects: Project[], t: (en: string, ja: string) => string): string {
  const path = resolveSessionProject(cwd, association, projects);
  if (path) return projectName(dedupeProjects(projects).find((project) => sameDirectory(project.path, path)), path);
  return cwd.trim() ? workspaceLabel(cwd, t) : "";
}

export function projectLabel(
  cwd: string,
  associatedProject: string,
  projects: Project[],
  otherLabel = "Other folder",
): ProjectBreadcrumb {
  const folder = cwd.trim();
  const list = dedupeProjects(projects);
  const resolved = resolveSessionProject(folder, associatedProject, list);
  if (resolved) {
    const known = list.find((project) => sameDirectory(project.path, resolved));
    return { kind: "project", projectName: projectName(known, resolved), subPath: relativeSubPath(folder, resolved) };
  }
  return { kind: "other", label: otherLabel, path: lastSegments(folder, 2) };
}
