export const mentionLimit = 30;

const nameSegment = (path: string) => {
  const parts = path.split("/").filter(Boolean);
  return parts.length ? parts[parts.length - 1] : path;
};

export type MentionTrigger = {

  query: string;

  start: number;

  end: number;
};

export function findMention(value: string, caret: number): MentionTrigger | null {
  const bounded = Math.max(0, Math.min(caret, value.length));
  const before = value.slice(0, bounded);
  const match = /(^|\s)@([^\s@]*)$/.exec(before);
  if (!match) return null;
  const query = match[2];
  const at = bounded - query.length - 1;
  const rest = value.slice(bounded).match(/^[^\s@]*/)?.[0] || "";
  return { query, start: at, end: bounded + rest.length };
}

export function fuzzyScore(target: string, query: string): number {
  if (!query) return 1;
  const text = target.toLowerCase();
  const needle = query.toLowerCase();
  const base = text.lastIndexOf("/") + 1;
  let score = 0;
  let cursor = 0;
  let previous = -2;
  for (const char of needle) {
    const found = text.indexOf(char, cursor);
    if (found < 0) return -1;
    score += 1;
    if (found === previous + 1) score += 3;
    if (found === 0 || "/._- ".includes(text[found - 1])) score += 2;
    if (found >= base) score += 1;
    previous = found;
    cursor = found + 1;
  }
  if (text.slice(base).startsWith(needle)) score += 6;
  if (text.includes(needle)) score += 4;
  return score - target.length / 200;
}

export function rankFiles(files: string[], query: string, limit = mentionLimit): string[] {
  const needle = query.toLowerCase();
  return files
    .map((path) => ({ path, score: fuzzyScore(path, needle) }))
    .filter((entry) => entry.score >= 0)
    .sort((a, b) => b.score - a.score || a.path.localeCompare(b.path))
    .slice(0, limit)
    .map((entry) => entry.path);
}

export function insertMention(
  value: string,
  trigger: MentionTrigger,
  path: string,
): { value: string; caret: number } {
  const snippet = `@${path} `;
  return {
    value: value.slice(0, trigger.start) + snippet + value.slice(trigger.end),
    caret: trigger.start + snippet.length,
  };
}

export function fileMentionsInPrompt(prompt: string): string[] {
  const found: string[] = [];
  for (const match of prompt.matchAll(/(^|\s)@([^\s@`]+)/g)) {
    const path = match[2].replace(/[.,;:!?)\]]+$/, "");
    if (/[./]/.test(path) && !found.includes(path)) found.push(path);
  }
  return found;
}

export function fileDisplayName(path: string): string {
  return nameSegment(path);
}

