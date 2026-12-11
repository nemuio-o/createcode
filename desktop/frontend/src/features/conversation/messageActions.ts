import type { StoredMessage } from "../../api";

/**
 * What a regenerate request needs: the last reply, the request it answered,
 * and the message the conversation rewinds through (the one just before the
 * request). `targetSeq` is null when the request is the first message, since
 * the rewind API cannot remove every message.
 */
export type RegeneratePlan = {
  assistantSeq: number;
  userSeq: number;
  userText: string;
  targetSeq: number | null;
};

export function findLastIndex<T>(items: T[], match: (item: T) => boolean): number {
  for (let index = items.length - 1; index >= 0; index -= 1) {
    if (match(items[index])) return index;
  }
  return -1;
}

const hasText = (message: StoredMessage) => Boolean(message.Message.content?.trim());

export function regeneratePlan(messages: StoredMessage[]): RegeneratePlan | null {
  const userIndex = findLastIndex(messages, (message) => message.Message.role === "user" && hasText(message));
  if (userIndex < 0) return null;
  const assistantIndex = findLastIndex(messages, (message) => message.Message.role === "assistant" && hasText(message));
  if (assistantIndex < userIndex) return null;
  const previous = userIndex > 0 ? messages[userIndex - 1] : undefined;
  return {
    assistantSeq: messages[assistantIndex].Seq,
    userSeq: messages[userIndex].Seq,
    userText: messages[userIndex].Message.content,
    targetSeq: previous ? previous.Seq : null,
  };
}

export function lastAssistantSeq(messages: StoredMessage[]): number {
  const index = findLastIndex(messages, (message) => message.Message.role === "assistant" && hasText(message));
  return index >= 0 ? messages[index].Seq : -1;
}

export function excerpt(text: string, max = 120): string {
  const collapsed = text.replace(/\s+/g, " ").trim();
  if (!collapsed) return "";
  return collapsed.length > max ? `${collapsed.slice(0, Math.max(1, max - 1))}…` : collapsed;
}
