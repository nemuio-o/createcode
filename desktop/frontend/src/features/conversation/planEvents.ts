import type { EventRow } from "../../api";

export type PlanStepStatus = "pending" | "in_progress" | "completed";

export type PlanStep = { step: string; status: PlanStepStatus };

export type PlanStatus = "draft" | "awaiting_approval" | "approved" | "rejected" | "superseded";

export type Plan = {
  session_id: string;
  version: number;
  summary: string;
  steps: string[];
  files: string[];
  verification: string[];
  status: PlanStatus;
  comment: string;
  decision: string;
  decided_by: string;
  created_at: number;
  updated_at: number;
  decided_at: number;
};

export type PlanDecision = "approve" | "revise" | "reject";

export type Translate = (english: string, japanese: string) => string;

function parsePayload(event: EventRow): unknown {
  if (event.type !== "plan") return undefined;
  try {
    return JSON.parse(event.payload);
  } catch {
    return undefined;
  }
}

function isStepStatus(value: unknown): value is PlanStepStatus {
  return value === "pending" || value === "in_progress" || value === "completed";
}

export function latestPlanSteps(events: EventRow[]): PlanStep[] | undefined {
  let latest: { id: number; steps: PlanStep[] } | undefined;
  for (const event of events) {
    if (event.type !== "plan") continue;
    let payload: unknown;
    try {
      payload = JSON.parse(event.payload);
    } catch {
      continue;
    }
    if (!Array.isArray(payload)) continue;
    if (latest && event.id <= latest.id) continue;
    const steps: PlanStep[] = [];
    for (const row of payload) {
      if (!row || typeof row !== "object" || Array.isArray(row)) continue;
      const record = row as Record<string, unknown>;
      if (typeof record.step !== "string" || !record.step.trim()) continue;
      steps.push({ step: record.step, status: isStepStatus(record.status) ? record.status : "pending" });
    }
    latest = { id: event.id, steps };
  }
  return latest?.steps;
}

export function latestPlanSignal(events: EventRow[]): number {
  let signal = 0;
  for (const event of events) {
    if (event.type !== "plan" || event.id <= signal) continue;
    let payload: unknown;
    try {
      payload = JSON.parse(event.payload);
    } catch {
      continue;
    }
    if (payload && typeof payload === "object" && !Array.isArray(payload)) signal = event.id;
  }
  return signal;
}

export function planStatusLabel(status: PlanStatus, t: Translate): string {
  switch (status) {
    case "awaiting_approval": return t("Awaiting your approval", "承認待ち");
    case "approved": return t("Approved", "承認済み");
    case "rejected": return t("Rejected", "却下");
    case "draft": return t("Changes requested", "修正を依頼中");
    case "superseded": return t("Superseded", "置き換え済み");
    default: return t("Draft", "下書き");
  }
}
