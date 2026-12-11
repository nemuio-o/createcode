import type { Session } from "../../api";

/**
 * Builds the draft block placed in another session's composer. It is a quote
 * so the receiving session can see where the text came from; nothing is sent.
 */
export function quotedBlock(fromTitle: string, text: string): string {
  const header = `From ${fromTitle.trim() || "untitled session"}:`;
  const body = text
    .replace(/\r\n/g, "\n")
    .replace(/\n+$/, "")
    .split("\n")
    .map((line) => (line ? `> ${line}` : ">"))
    .join("\n");
  return `${header}\n${body}`;
}

/** Moves the highlighted result by `step`, wrapping at both ends. */
export function moveTargetIndex(current: number, count: number, step: number): number {
  if (count <= 0) return 0;
  return ((current + step) % count + count) % count;
}

/** Keeps a highlighted result index inside the visible list. */
export function clampTargetIndex(current: number, count: number): number {
  return Math.min(Math.max(0, current), Math.max(0, count - 1));
}

/** Other sessions matching every search word, most recently used first. */
export function filterSendTargets(sessions: Session[], currentID: string, query: string): Session[] {
  const words = query.trim().toLowerCase().split(/\s+/).filter(Boolean);
  return sessions
    .filter((session) => !session.archived && session.id !== currentID)
    .filter((session) => {
      const haystack = `${session.title || ""} ${session.cwd || ""}`.toLowerCase();
      return words.every((word) => haystack.includes(word));
    })
    .sort((left, right) => Number(Boolean(right.pinned)) - Number(Boolean(left.pinned)) || (right.updated_at || 0) - (left.updated_at || 0))
    .slice(0, 50);
}
