import type { StoredMessage } from "../../api";

export type UncertainCode = "truncated" | "filtered" | "tool_failed";

const ORDER: UncertainCode[] = ["truncated", "filtered", "tool_failed"];

export function uncertainReasons(message: StoredMessage): UncertainCode[] {
  if (message.Message.role !== "assistant") return [];
  const codes = new Set((message.Meta?.uncertain ?? []).map((item) => item.code));
  return ORDER.filter((code) => codes.has(code));
}

export function toolResultFailed(message: StoredMessage | undefined): boolean {
  const meta = message?.Meta;
  return Boolean(meta && (meta.is_error || (typeof meta.exit_code === "number" && meta.exit_code !== 0)));
}

