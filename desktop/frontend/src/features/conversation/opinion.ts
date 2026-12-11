/**
 * Second opinion: POST /opinion sends a question to 1-3 models at once and
 * returns each model's reply. Nothing is written to the conversation, so the
 * helpers here only build the request and selectable models.
 */

export type OpinionItem = { model: string; content?: string; error?: string };

export type OpinionRequest = { prompt: string; models: string[]; system?: string };

export type OpinionModelChoice = { id: string; name: string; group: string };

/** The most models one request may name. */
export const OPINION_MODEL_LIMIT = 3;

/**
 * The system prompt asks for a critique rather than a rewrite. Kept short so
 * each answer stays scannable beside the original reply.
 */
export const OPINION_SYSTEM =
  "You are giving a concise second opinion on another AI's answer. Say what is right, " +
  "point out mistakes or missing details, and say what you would do differently. Keep it short.";

/** The question sent to the models: the user request followed by the reply. */
export function opinionQuestion(userRequest: string, reply: string): string {
  const request = userRequest.trim();
  const answer = reply.trim();
  const parts: string[] = [];
  if (request) parts.push(`The user asked:\n${request}`);
  if (answer) parts.push(`The assistant answered:\n${answer}`);
  return parts.join("\n\n");
}

export function opinionRequestBody(question: string, models: string[]): OpinionRequest {
  return { prompt: question, models: [...models], system: OPINION_SYSTEM };
}

/**
 * The user request that led to the reply at `assistantSeq`: the closest earlier
 * user message with text. Returns "" when there is none. Tool messages and
 * other assistant turns in between are skipped.
 */
export function precedingUserRequest(messages: Array<{ Seq: number; Message: { role: string; content: string } }>, assistantSeq: number): string {
  for (let index = messages.length - 1; index >= 0; index -= 1) {
    const message = messages[index];
    if (message.Seq >= assistantSeq) continue;
    if (message.Message.role === "user" && message.Message.content?.trim()) return message.Message.content;
  }
  return "";
}

/** Models other than the session's current one, capped at the request limit. */
export function selectableOpinionModels<T extends OpinionModelChoice>(models: T[], currentModel: string): T[] {
  return models.filter((model) => model.id !== currentModel);
}

/** True when the query (trimmed, case-insensitive) occurs in the model name or provider. */
export function matchesOpinionFilter(model: OpinionModelChoice, query: string): boolean {
  const needle = query.trim().toLowerCase();
  if (!needle) return true;
  return [model.name, model.group].some((value) => (value || "").toLowerCase().includes(needle));
}

/**
 * Splits the choices for display. Without a filter every model is listed in its
 * original order. While filtering, the chosen models stay pinned first even
 * when they do not match, so a hidden choice is never lost from view.
 */
export function splitOpinionModels<T extends OpinionModelChoice>(
  models: T[],
  selected: string[],
  query: string,
): { pinned: T[]; matches: T[] } {
  const needle = query.trim();
  if (!needle) return { pinned: [], matches: [...models] };
  const chosen = (model: T) => selected.includes(model.id);
  return {
    pinned: models.filter(chosen),
    matches: models.filter((model) => !chosen(model) && matchesOpinionFilter(model, needle)),
  };
}

/** True when the chosen count is within the allowed range. */
export function isOpinionSelectionValid(models: string[]): boolean {
  return models.length >= 1 && models.length <= OPINION_MODEL_LIMIT;
}

/** Adds or removes one model while respecting the limit. */
export function toggleOpinionModel(selected: string[], id: string): string[] {
  if (selected.includes(id)) return selected.filter((value) => value !== id);
  if (selected.length >= OPINION_MODEL_LIMIT) return selected;
  return [...selected, id];
}

export type OpinionResultView = { model: string; content: string; error: string };

/** Normalized per-model results for rendering; falls back to the id as a label. */
export function normalizeOpinionItems(items: OpinionItem[] | null | undefined): OpinionResultView[] {
  return (items || []).map((item) => ({
    model: item.model || "",
    content: typeof item.content === "string" ? item.content : "",
    error: typeof item.error === "string" ? item.error : "",
  }));
}
