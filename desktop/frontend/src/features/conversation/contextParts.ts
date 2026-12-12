export type ContextPartKind = "system" | "rules" | "memory" | "skill" | "agent" | "tools" | "attachment";

export type ContextPart = {
  kind: ContextPartKind;
  name: string;
  path?: string;
  text: string;
  tokens: number;
};

export type ContextResponse = {
  sessionID: string;
  messageCount: number;
  totalTokens: number;
  parts: ContextPart[];
};

export const CONTEXT_KIND_ORDER: ContextPartKind[] = [
  "system",
  "rules",
  "memory",
  "skill",
  "agent",
  "tools",
  "attachment",
];

export function contextKindLabelKey(kind: string): ContextPartKind | "other" {
  return (CONTEXT_KIND_ORDER as string[]).includes(kind) ? (kind as ContextPartKind) : "other";
}

export type ContextGroup = { kind: ContextPartKind | "other"; parts: ContextPart[]; tokens: number };

export function groupContextParts(parts: ContextPart[]): ContextGroup[] {
  const groups = new Map<ContextPartKind | "other", ContextPart[]>();
  for (const part of parts) {
    const kind = contextKindLabelKey(part.kind);
    const list = groups.get(kind);
    if (list) list.push(part);
    else groups.set(kind, [part]);
  }
  const ordered: Array<ContextPartKind | "other"> = [...CONTEXT_KIND_ORDER, "other"];
  return ordered
    .filter((kind) => groups.has(kind))
    .map((kind) => {
      const list = groups.get(kind)!;
      return { kind, parts: list, tokens: sumTokens(list) };
    });
}

type Translate = (english: string, japanese: string) => string;

export function tokenCountLabel(count: number, t: Translate): string {
  const shown = count.toLocaleString();
  return count === 1 ? t("1 token", "1 トークン") : t(`${shown} tokens`, `${shown} トークン`);
}

export function contextSummaryLabel(data: Pick<ContextResponse, "messageCount" | "totalTokens">, t: Translate): string {
  const instructions = t(`Instructions: ${tokenCountLabel(data.totalTokens, t)}`, `指示：${tokenCountLabel(data.totalTokens, t)}`);
  const history = data.messageCount === 1
    ? t("History: 1 message (tokens unavailable)", "履歴：1 件（トークン数は取得できません）")
    : t(`History: ${data.messageCount.toLocaleString()} messages (tokens unavailable)`, `履歴：${data.messageCount.toLocaleString()} 件（トークン数は取得できません）`);
  return `${instructions} · ${history}`;
}

export function sumTokens(parts: ContextPart[]): number {
  return parts.reduce((total, part) => total + (Number.isFinite(part.tokens) ? part.tokens : 0), 0);
}

export function normalizeContext(input: Partial<ContextResponse> | null | undefined): ContextResponse {
  const parts = Array.isArray(input?.parts)
    ? input!.parts.filter((part): part is ContextPart => !!part && typeof part === "object" && typeof part.kind === "string")
    : [];
  const messageCount = Number.isFinite(input?.messageCount) ? Number(input!.messageCount) : 0;
  const totalTokens = Number.isFinite(input?.totalTokens) ? Number(input!.totalTokens) : sumTokens(parts);
  return {
    sessionID: String(input?.sessionID || ""),
    messageCount,
    totalTokens,
    parts,
  };
}

