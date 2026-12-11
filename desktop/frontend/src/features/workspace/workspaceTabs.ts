export const DEFAULT_PANELS = ["Files", "Shell", "Git", "Diff:*"];
export const FIXED_PANELS = ["Files", "Shell", "Git", "Diff:*"];
/** Panels that only open from the "+" menu and are never part of a default layout. */
export const OPTIONAL_PANELS = ["GitHub", "Worktrees", "Workflows"];

export function isValidPanel(panel: unknown): panel is string {
  return (
    typeof panel === "string" &&
    (panel === "Files" ||
      panel === "Shell" ||
      panel === "Git" ||
      OPTIONAL_PANELS.includes(panel) ||
      panel.startsWith("Editor:") ||
      panel.startsWith("Diff:"))
  );
}

export function normalizePanels(saved: unknown): string[] {
  if (!Array.isArray(saved)) return [...DEFAULT_PANELS];
  return [...new Set(saved.filter(isValidPanel))];
}

export function closePanel(
  panels: string[],
  id: string,
): { panels: string[]; next: string } {
  const index = panels.indexOf(id);
  if (index < 0) return { panels, next: "" };
  const remaining = panels.filter((panel) => panel !== id);
  return { panels: remaining, next: remaining[Math.min(index, remaining.length - 1)] || "" };
}

export function movePanel(panels: string[], id: string, delta: number): string[] {
  const from = panels.indexOf(id);
  if (from < 0 || !Number.isFinite(delta) || delta === 0) return panels;
  const to = Math.max(0, Math.min(panels.length - 1, from + Math.trunc(delta)));
  if (to === from) return panels;
  const next = [...panels];
  next.splice(from, 1);
  next.splice(to, 0, id);
  return next;
}

export function movePanelTo(
  panels: string[],
  id: string,
  targetId: string,
): string[] {
  const from = panels.indexOf(id);
  const to = panels.indexOf(targetId);
  if (from < 0 || to < 0 || from === to) return panels;
  const next = panels.filter((panel) => panel !== id);
  const target = next.indexOf(targetId);
  next.splice(from < to ? target + 1 : target, 0, id);
  return next;
}

export function closedFixedPanels(panels: string[]): string[] {
  return FIXED_PANELS.filter((panel) => !panels.includes(panel));
}

/** Optional panels that the "+" menu can still open. */
export function closedOptionalPanels(panels: string[]): string[] {
  return OPTIONAL_PANELS.filter((panel) => !panels.includes(panel));
}

/** Everything the "+" menu offers, fixed panels first. */
export function closedPanelsForMenu(panels: string[]): string[] {
  return [...closedFixedPanels(panels), ...closedOptionalPanels(panels)];
}
