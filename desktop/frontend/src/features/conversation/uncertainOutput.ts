import type { StoredMessage } from "../../api";

// C1: the server marks an answer when it knows a fact that makes it less certain
// (docs/archive/createcode-c0-api-plan-2026-12.md 2-1). The screen never guesses from text.
export type UncertainCode = "truncated" | "filtered" | "tool_failed";

const ORDER: UncertainCode[] = ["truncated", "filtered", "tool_failed"];

/** Known reasons on an assistant message, most important first; unknown codes are dropped. */
export function uncertainReasons(message: StoredMessage): UncertainCode[] {
  if (message.Message.role !== "assistant") return [];
  const codes = new Set((message.Meta?.uncertain ?? []).map((item) => item.code));
  return ORDER.filter((code) => codes.has(code));
}

/** A tool result the server recorded as failed (an error or a non-zero exit code). */
export function toolResultFailed(message: StoredMessage | undefined): boolean {
  const meta = message?.Meta;
  return Boolean(meta && (meta.is_error || (typeof meta.exit_code === "number" && meta.exit_code !== 0)));
}
