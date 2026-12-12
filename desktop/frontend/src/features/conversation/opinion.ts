export type OpinionItem = { model: string; content?: string; error?: string };

export type OpinionRequest = { prompt: string; models: string[]; system?: string };

export type OpinionModelChoice = { id: string; name: string; group: string };

export const OPINION_MODEL_LIMIT = 3;

export const OPINION_SYSTEM =
  "You are giving a concise second opinion on another AI's answer. Say what is right, " +
  "point out mistakes or missing details, and say what you would do differently. Keep it short.";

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

export function precedingUserRequest(messages: Array<{ Seq: number; Message: { role: string; content: string } }>, assistantSeq: number): string {
  for (let index = messages.length - 1; index >= 0; index -= 1) {
    const message = messages[index];
    if (message.Seq >= assistantSeq) continue;
    if (message.Message.role === "user" && message.Message.content?.trim()) return message.Message.content;
  }
  return "";
}

export function selectableOpinionModels<T extends OpinionModelChoice>(models: T[], currentModel: string): T[] {
  return models.filter((model) => model.id !== currentModel);
}

export function matchesOpinionFilter(model: OpinionModelChoice, query: string): boolean {
  const needle = query.trim().toLowerCase();
  if (!needle) return true;
  return [model.name, model.group].some((value) => (value || "").toLowerCase().includes(needle));
}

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

export function isOpinionSelectionValid(models: string[]): boolean {
  return models.length >= 1 && models.length <= OPINION_MODEL_LIMIT;
}

export function toggleOpinionModel(selected: string[], id: string): string[] {
  if (selected.includes(id)) return selected.filter((value) => value !== id);
  if (selected.length >= OPINION_MODEL_LIMIT) return selected;
  return [...selected, id];
}

export type OpinionResultView = { model: string; content: string; error: string };

export function normalizeOpinionItems(items: OpinionItem[] | null | undefined): OpinionResultView[] {
  return (items || []).map((item) => ({
    model: item.model || "",
    content: typeof item.content === "string" ? item.content : "",
    error: typeof item.error === "string" ? item.error : "",
  }));
}

