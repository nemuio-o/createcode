import type { Approval, PendingQuestion, WaitingPlan } from "../../api";

/** What can wait for the user's decision. Every surface counts and names these three the same way. */
export type WaitingKind = "approval" | "question" | "plan";
export type WaitingCounts = Record<WaitingKind, number>;
export type WaitingSources = { approvals: readonly Approval[]; questions?: readonly PendingQuestion[]; plans?: readonly WaitingPlan[] };

type Translate = (english: string, japanese: string) => string;

export const NOTHING_WAITING: WaitingCounts = { approval: 0, question: 0, plan: 0 };

export const isPending = (item: { status?: string }) => !item.status || item.status === "pending";

/** What waits for a decision in every thread together. */
export function waitingInAll({ approvals, questions = [], plans = [] }: WaitingSources): WaitingCounts {
  return { approval: approvals.filter(isPending).length, question: questions.filter(isPending).length, plan: plans.length };
}

/** What waits for a decision in one thread. */
export function waitingIn(sessionID: string, { approvals, questions = [], plans = [] }: WaitingSources): WaitingCounts {
  return {
    approval: approvals.filter((item) => item.session === sessionID && isPending(item)).length,
    question: questions.filter((item) => item.session === sessionID && isPending(item)).length,
    plan: plans.filter((item) => item.session === sessionID).length,
  };
}

export type WaitingEntry = { id: string; session: string; kind: WaitingKind; detail: string; at: number };

/** Every decision that waits, newest first, whatever its kind. */
export function waitingEntries({ approvals, questions = [], plans = [] }: WaitingSources): WaitingEntry[] {
  const entries = new Map<string, WaitingEntry>();
  const add = (entry: WaitingEntry) => { if (!entries.has(entry.id)) entries.set(entry.id, entry); };
  for (const item of approvals) if (item?.id && isPending(item)) add({ id: `approval-${item.id}`, session: item.session, kind: "approval", detail: item.tool, at: item.requested_at || 0 });
  for (const item of questions) if (item?.id && isPending(item)) add({ id: `question-${item.id}`, session: item.session, kind: "question", detail: item.questions?.[0]?.question || "", at: item.created_at || 0 });
  for (const item of plans) add({ id: `plan-${item.session}-${item.version}`, session: item.session, kind: "plan", detail: item.summary, at: item.created_at || 0 });
  return [...entries.values()].sort((left, right) => right.at - left.at);
}

export function waitingTotal(counts: WaitingCounts): number {
  return counts.approval + counts.question + counts.plan;
}

export function waitingKindWord(kind: WaitingKind, t: Translate): string {
  if (kind === "plan") return t("Plan", "計画");
  return kind === "question" ? t("Question", "質問") : t("Approval", "承認");
}

/** The breakdown alone: "Approval 2, Question 1". */
export function waitingKindsText(counts: WaitingCounts, t: Translate): string {
  return (["approval", "question", "plan"] as const).filter((kind) => counts[kind] > 0).map((kind) => `${waitingKindWord(kind, t)} ${counts[kind]}`).join(t(", ", "・"));
}

/** "Waiting for you: Plan", or "Waiting for you (3): Approval 2, Question 1". */
export function waitingLabel(counts: WaitingCounts, t: Translate): string {
  const total = waitingTotal(counts);
  const kinds = (["approval", "question", "plan"] as const).filter((kind) => counts[kind] > 0);
  if (total <= 1) return kinds.length ? t(`Waiting for you: ${waitingKindWord(kinds[0], t)}`, `判断待ち：${waitingKindWord(kinds[0], t)}`) : t("Waiting for you", "判断待ち");
  const parts = waitingKindsText(counts, t);
  return t(`Waiting for you (${total}): ${parts}`, `判断待ち ${total} 件：${parts}`);
}
