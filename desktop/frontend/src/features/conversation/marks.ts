import type { StoredMessage } from "../../api";

/** Marked message sequence numbers for one server and session. */
export type Marks = Record<number, true>;

const KEY_PREFIX = "createcode.marks.v1";

export function marksStorageKey(server: string, sessionID: string): string {
  return `${KEY_PREFIX}:${server || "local"}:${sessionID || ""}`;
}

export function parseMarks(raw: string | null | undefined): Marks {
  if (!raw) return {};
  try {
    const value: unknown = JSON.parse(raw);
    if (!value || typeof value !== "object" || Array.isArray(value)) return {};
    const marks: Marks = {};
    for (const [key, flag] of Object.entries(value as Record<string, unknown>)) {
      const seq = Number(key);
      if (flag === true && Number.isSafeInteger(seq) && seq >= 0) marks[seq] = true;
    }
    return marks;
  } catch {
    return {};
  }
}

export function serializeMarks(marks: Marks): string | null {
  return Object.keys(marks).length ? JSON.stringify(marks) : null;
}

export function toggleMark(marks: Marks, seq: number): Marks {
  const next: Marks = { ...marks };
  if (next[seq]) delete next[seq];
  else next[seq] = true;
  return next;
}

/** Reads the saved marks; storage being unavailable simply means no marks. */
export function loadMarks(key: string): Marks {
  try {
    return parseMarks(localStorage.getItem(key));
  } catch {
    return {};
  }
}

/** Saves the marks; returns false when this device cannot persist them. */
export function saveMarks(key: string, marks: Marks): boolean {
  try {
    const value = serializeMarks(marks);
    if (value) localStorage.setItem(key, value);
    else localStorage.removeItem(key);
    return true;
  } catch {
    return false;
  }
}

export type MarkedMessage = { seq: number; role: string; text: string };

export function markedMessages(messages: StoredMessage[], marks: Marks): MarkedMessage[] {
  return messages
    .filter((message) => marks[message.Seq])
    .map((message) => ({
      seq: message.Seq,
      role: message.Message.role,
      text: message.Message.content || "",
    }));
}
