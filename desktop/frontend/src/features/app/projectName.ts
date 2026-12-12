export function projectDisplayName(project: { name?: string; path: string }) {
  return project.name || project.path.replace(/[\\/]+$/, "").split(/[\\/]/).pop() || project.path;
}

