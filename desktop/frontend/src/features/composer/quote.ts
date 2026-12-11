/** Pure helpers for quoting a message back into the composer. */

/** Prefixes every line of `text` with "> ". Blank lines become ">". */
export function quotedLines(text: string): string {
  return text
    .replace(/\r\n?/g, "\n")
    .split("\n")
    .map((line) => (line.length ? `> ${line}` : ">"))
    .join("\n");
}

/** The quoted block to insert, with a blank line before a new reply. */
export function quoteBlock(text: string): string {
  const trimmed = text.replace(/\s+$/, "");
  return `${quotedLines(trimmed)}\n\n`;
}

/** Inserts a fragment at [start, end) and reports the new caret. */
export function insertAtCursor(
  value: string,
  start: number,
  end: number,
  fragment: string,
): { value: string; caret: number } {
  const from = Math.max(0, Math.min(start, value.length));
  const to = Math.max(from, Math.min(end, value.length));
  const prefix = value.slice(0, from);
  // Start the quote on its own line without gluing it to existing text.
  const glue = prefix && !prefix.endsWith("\n") ? "\n" : "";
  const inserted = glue + fragment;
  return {
    value: prefix + inserted + value.slice(to),
    caret: from + inserted.length,
  };
}

/** Text selected inside a message element, or "" when nothing is selected.
 *
 *  Only a non-empty selection anchored inside `element` counts, so a selection
 *  elsewhere on the page never leaks into a quoted reply. */
export function selectedTextWithin(element: Element | null | undefined, selection?: Selection | null): string {
  if (!element) return "";
  const chosen = selection ?? (typeof window !== "undefined" ? window.getSelection() : null);
  if (!chosen || chosen.isCollapsed || chosen.rangeCount === 0) return "";
  const range = chosen.getRangeAt(0);
  if (!element.contains(range.commonAncestorContainer)) return "";
  const text = chosen.toString();
  return text.trim() ? text : "";
}
