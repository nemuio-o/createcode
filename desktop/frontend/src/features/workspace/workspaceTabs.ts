import { siteAddress } from "./siteTabs.ts";

/** Nothing is open until it is asked for; the empty state lists what can be opened. */
export const DEFAULT_PANELS: string[] = [];
/** What used to be opened for everyone. A saved layout that is still exactly this was never chosen, so it starts empty too. */
const OLD_DEFAULT_PANELS = ["Files", "Shell", "Git", "Diff:*"];
/** The tab + opens. It is never saved, and goes away once something else is in front. */
export const NEW_PANEL = "New";
/** The thread details. Never saved with a layout: the preference decides whether they are a tab. */
export const DETAILS_PANEL = "Details";
export const SITE_PREFIX = "Site:";
export const FIXED_PANELS = ["Files", "Shell", "Git", "Diff:*"];

export const OPTIONAL_PANELS = ["GitHub", "Worktrees", "Workflows"];

export function isValidPanel(panel: unknown): panel is string {
  return (
    typeof panel === "string" &&
    (panel === "Files" ||
      panel === "Shell" ||
      panel === "Git" ||
      OPTIONAL_PANELS.includes(panel) ||
      panel.startsWith("Editor:") ||
      panel.startsWith("Diff:") ||
      (panel.startsWith(SITE_PREFIX) && siteAddress(panel.slice(SITE_PREFIX.length)) !== ""))
  );
}

export function normalizePanels(saved: unknown): string[] {
  if (!Array.isArray(saved)) return [...DEFAULT_PANELS];
  const panels = [...new Set(saved.filter(isValidPanel))];
  return panels.length === OLD_DEFAULT_PANELS.length && panels.every((panel, index) => panel === OLD_DEFAULT_PANELS[index]) ? [...DEFAULT_PANELS] : panels;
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

export function closedOptionalPanels(panels: string[]): string[] {
  return OPTIONAL_PANELS.filter((panel) => !panels.includes(panel));
}

export function closedPanelsForMenu(panels: string[]): string[] {
  return [...closedFixedPanels(panels), ...closedOptionalPanels(panels)];
}

