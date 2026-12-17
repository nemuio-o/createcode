// Placeholder titles that older clients and the CLI store for a new thread.
// They are internal defaults, not names a person chose, so the UI treats them as
// "no title yet" and shows its own fallback instead of "(chat)".
const PLACEHOLDER_TITLES = new Set(["(chat)", "new section", "new session", "new thread", "untitled"]);

export function isPlaceholderTitle(title: string | undefined | null): boolean {
  const value = (title || "").trim();
  return !value || PLACEHOLDER_TITLES.has(value.toLowerCase());
}

/** Returns the list with placeholder titles cleared so every view uses its fallback label. */
export function withThreadTitles<T extends { title?: string }>(list: T[]): T[] {
  let changed = false;
  const next = list.map((item) => {
    if (item.title && isPlaceholderTitle(item.title)) {
      changed = true;
      return { ...item, title: "" };
    }
    return item;
  });
  return changed ? next : list;
}

// Temporary threads live in a server-made folder such as
// C:\Users\me\.createcode\workspaces\ses_0123abcd. The folder name is an internal ID,
// so the UI says "Temporary workspace" and keeps the full path for tooltips and details.
const TEMPORARY_WORKSPACE = /[\\/]workspaces[\\/]ses_[0-9a-z]+[\\/]?$/i;

export function isTemporaryWorkspace(cwd: string | undefined | null): boolean {
  return TEMPORARY_WORKSPACE.test(cwd || "");
}

/** Short, human label for a working folder: its last segment, or "Temporary workspace". */
export function workspaceLabel(cwd: string | undefined | null, t: (en: string, ja: string) => string): string {
  if (isTemporaryWorkspace(cwd)) return t("Temporary workspace", "一時ワークスペース");
  return (cwd || "").split(/[\\/]/).filter(Boolean).at(-1) || t("No working folder", "作業フォルダなし");
}
