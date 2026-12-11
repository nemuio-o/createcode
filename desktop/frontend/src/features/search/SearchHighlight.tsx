import type { ReactNode } from "react";

function escapeRegExp(value: string) { return value.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"); }

export function SearchHighlight({ text, term }: { text: string; term: string }): ReactNode {
  if (!term) return text;
  const pattern = new RegExp(`(${escapeRegExp(term)})`, "ig");
  return text.split(pattern).map((part, index) => part.toLowerCase() === term.toLowerCase()
    ? <mark key={index}>{part}</mark>
    : part);
}
