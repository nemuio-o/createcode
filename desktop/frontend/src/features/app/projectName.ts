/** The short name a project goes by everywhere (sidebar tree, Ctrl+K, the
 *  project scope select): its name, or else the last folder of its path. */
export function projectDisplayName(project: { name?: string; path: string }) {
  return project.name || project.path.replace(/[\\/]+$/, "").split(/[\\/]/).pop() || project.path;
}
