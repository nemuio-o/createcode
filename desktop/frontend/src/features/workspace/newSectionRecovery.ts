import { deleteRecoveryDraft, listRecoveryDrafts, saveRecoveryDraft } from "./draftRecovery";
import { goalPlanError, goalPlanRequest, normalizeGoalPlan } from "./goalPlan";
import type { GoalPlanDraft } from "./goalPlan";
import { retryTransient } from "../app/transientRetry";

export const NEW_SECTION_IDEMPOTENCY_TTL_MS = 24 * 60 * 60 * 1000;
export type NewSectionAttachment =
  | { id: string; name: string; kind: "image"; mediaType: "image/png" | "image/jpeg" | "image/webp" | "image/gif"; data: string; promptText?: string }
  | { id: string; name: string; kind: "office"; data: string }
  | { id: string; name: string; kind: "text"; text: string };
export type NewSectionDraft = { text: string; cwd: string; model: string; mode: string; effort: string; files: string; attachments?: NewSectionAttachment[]; agentName?: string } & Partial<GoalPlanDraft>;
export type NewSectionPhase = "draft" | "creating-session" | "session-created" | "sending-first-prompt" | "needs-verification";
export type NewSectionRecovery = {
  version: 1;
  sectionId: string;
  workspace: string;
  projectPath?: string;
  draft: NewSectionDraft;
  phase: NewSectionPhase;
  createdAt: string;
  createRequest?: { key: string; startedAt: string; signature: string; renderedPrompt: string };
  firstPrompt?: { key: string; startedAt: string; originalText: string; renderedPrompt: string; mode: string; effort: string; agentName?: string; sessionId: string; images?: string[]; goal?: string; done?: string; maxTurns?: number; autoContinue?: boolean };
  diagnostics?: NewSectionDiagnostic[];
  warning?: string;
};

export type NewSectionDiagnostic = {
  stage: "session-create" | "create-status";
  outcome: "request-failed" | "not-accepted" | "session-reserved" | "unknown" | "status-unavailable";
  at: string;
  httpStatus?: number;
  errorCode?: string;
  requestId?: string;
};

type StoredRecovery = { id: string; workspace: string; path: string; draft: string; kind?: string; updatedAt?: string };

export function newSectionRecoveryPath(sectionId: string) {
  if (!/^[a-zA-Z0-9-]{1,80}$/.test(sectionId)) throw new Error("invalid new-section identity");
  return `new-sections/${sectionId}.json`;
}

export function encodeNewSectionRecovery(record: NewSectionRecovery) {
  return JSON.stringify(record);
}

export function decodeNewSectionRecovery(value: string, workspace: string, sectionId: string): NewSectionRecovery | null {
  try {
    const record = JSON.parse(value) as Partial<NewSectionRecovery>;
    const pendingWorkspace = `pending:${sectionId}`;
    // Up to 0.11.0 a draft that was saved by closing its tab did not name its folder a second time.
    if (record.phase === "draft" && record.workspace === pendingWorkspace && record.projectPath === undefined && record.draft?.cwd) record.projectPath = record.draft.cwd;
    if (record.version !== 1 || record.sectionId !== sectionId || typeof record.workspace !== "string" || (workspace !== pendingWorkspace && workspace !== record.workspace) || !record.draft || typeof record.draft.text !== "string" || typeof record.draft.cwd !== "string" || (record.projectPath !== undefined && (typeof record.projectPath !== "string" || !record.projectPath.trim() || /[\0\r\n]/.test(record.projectPath))) || (record.draft.cwd && record.draft.cwd !== record.workspace && !(record.workspace === pendingWorkspace && record.draft.cwd === record.projectPath)) || (!record.draft.cwd && record.workspace !== pendingWorkspace) || typeof record.draft.model !== "string" || typeof record.draft.mode !== "string" || typeof record.draft.files !== "string" || (record.draft.attachments !== undefined && !validNewSectionAttachmentSet(record.draft.attachments)) || (record.draft.agentName !== undefined && typeof record.draft.agentName !== "string") || (record.draft.effort !== undefined && !["", "low", "medium", "high"].includes(record.draft.effort)) || (record.draft.goal !== undefined && typeof record.draft.goal !== "string") || (record.draft.done !== undefined && typeof record.draft.done !== "string") || (record.draft.autoContinue !== undefined && typeof record.draft.autoContinue !== "boolean") || (record.draft.maxTurns !== undefined && typeof record.draft.maxTurns !== "string") || !["draft", "creating-session", "session-created", "sending-first-prompt", "needs-verification"].includes(record.phase || "") || typeof record.createdAt !== "string") return null;
    if (record.draft.effort === undefined) record.draft.effort = "";
    if (record.draft.agentName === undefined) record.draft.agentName = "";
    Object.assign(record.draft, normalizeGoalPlan(record.draft));
    if (record.createRequest && (typeof record.createRequest.key !== "string" || !record.createRequest.key || typeof record.createRequest.startedAt !== "string" || !record.createRequest.startedAt || typeof record.createRequest.signature !== "string" || !record.createRequest.signature || typeof record.createRequest.renderedPrompt !== "string")) return null;
    if (["creating-session", "session-created"].includes(record.phase || "") && !record.createRequest) return null;
    if (record.firstPrompt && (typeof record.firstPrompt.key !== "string" || !record.firstPrompt.key || typeof record.firstPrompt.startedAt !== "string" || typeof record.firstPrompt.originalText !== "string" || typeof record.firstPrompt.renderedPrompt !== "string" || typeof record.firstPrompt.mode !== "string" || (record.firstPrompt.agentName !== undefined && typeof record.firstPrompt.agentName !== "string") || (record.firstPrompt.effort !== undefined && !["", "low", "medium", "high"].includes(record.firstPrompt.effort)) || typeof record.firstPrompt.sessionId !== "string" || (record.firstPrompt.images !== undefined && (!Array.isArray(record.firstPrompt.images) || record.firstPrompt.images.length > 4 || record.firstPrompt.images.some((path) => typeof path !== "string" || !isSafeNewSectionAttachmentPath(path)))) || (record.firstPrompt.goal !== undefined && typeof record.firstPrompt.goal !== "string") || (record.firstPrompt.done !== undefined && typeof record.firstPrompt.done !== "string") || (record.firstPrompt.maxTurns !== undefined && (!Number.isInteger(record.firstPrompt.maxTurns) || record.firstPrompt.maxTurns < 1 || record.firstPrompt.maxTurns > 100)) || (record.firstPrompt.autoContinue !== undefined && typeof record.firstPrompt.autoContinue !== "boolean"))) return null;
    if (record.firstPrompt?.agentName === undefined && record.firstPrompt) record.firstPrompt.agentName = record.draft.agentName;
    if (record.firstPrompt) record.firstPrompt.effort ||= record.draft.effort;
    if (record.firstPrompt) {
      record.firstPrompt.goal ??= record.draft.goal || "";
      record.firstPrompt.done ??= record.draft.autoContinue ? record.draft.done || "" : "";
      record.firstPrompt.maxTurns ??= record.draft.autoContinue ? Number(record.draft.maxTurns) || 1 : 1;
      record.firstPrompt.autoContinue ??= record.draft.autoContinue || false;
    }
    if (record.diagnostics !== undefined && (!Array.isArray(record.diagnostics) || record.diagnostics.length > 8 || record.diagnostics.some((entry) => !entry || !["session-create", "create-status"].includes(entry.stage) || !["request-failed", "not-accepted", "session-reserved", "unknown", "status-unavailable"].includes(entry.outcome) || typeof entry.at !== "string" || (entry.httpStatus !== undefined && !Number.isInteger(entry.httpStatus)) || (entry.errorCode !== undefined && !/^[a-zA-Z0-9_.-]{1,64}$/.test(entry.errorCode)) || (entry.requestId !== undefined && !/^[a-zA-Z0-9-]{1,64}$/.test(entry.requestId))))) return null;
    if ((record.phase === "session-created" || record.phase === "sending-first-prompt" || record.phase === "needs-verification") && !record.firstPrompt) return null;
    if (["session-created", "sending-first-prompt"].includes(record.phase || "") && !record.firstPrompt?.sessionId) return null;
    return record as NewSectionRecovery;
  } catch {
    return null;
  }
}

export function newSectionMayStart(record: NewSectionRecovery) {
  return record.phase === "draft" && !record.createRequest && !record.firstPrompt;
}

export function newSectionOutcomeExpired(startedAt: string, now = Date.now()) {
  const started = Date.parse(startedAt);
  return !Number.isFinite(started) || now - started >= NEW_SECTION_IDEMPOTENCY_TTL_MS;
}

export function newSectionSubmissionMatches(record: NewSectionRecovery, draft: NewSectionDraft) {
  return !!record.firstPrompt && record.firstPrompt.originalText === draft.text && record.firstPrompt.mode === draft.mode && (record.firstPrompt.agentName || "") === (draft.agentName || "") && sameNewSectionDraft(record.draft, draft);
}

function sameNewSectionDraft(left: NewSectionDraft, right: NewSectionDraft) {
  const leftGoal = normalizeGoalPlan(left);
  const rightGoal = normalizeGoalPlan(right);
  return left.text === right.text && left.model === right.model && left.mode === right.mode && left.effort === right.effort && left.files === right.files && JSON.stringify(left.attachments || []) === JSON.stringify(right.attachments || []) && (left.agentName || "") === (right.agentName || "") && leftGoal.goal === rightGoal.goal && leftGoal.done === rightGoal.done && leftGoal.autoContinue === rightGoal.autoContinue && leftGoal.maxTurns === rightGoal.maxTurns;
}

function validNewSectionAttachment(value: unknown): value is NewSectionAttachment {
  if (!value || typeof value !== "object") return false;
  const attachment = value as Partial<NewSectionAttachment>;
  if (typeof attachment.id !== "string" || !/^[a-zA-Z0-9-]{1,80}$/.test(attachment.id) || typeof attachment.name !== "string" || !attachment.name || attachment.name.length > 256) return false;
  if (attachment.kind === "text") return typeof attachment.text === "string" && attachment.text.length <= 5 * 1024 * 1024;
  if (attachment.kind === "office") return /\.(?:docx|xlsx|pptx)$/i.test(attachment.name) && typeof attachment.data === "string" && /^(?:[A-Za-z0-9+/]{4})*(?:[A-Za-z0-9+/]{2}==|[A-Za-z0-9+/]{3}=)?$/.test(attachment.data) && attachment.data.length <= Math.ceil((20 * 1024 * 1024) / 3) * 4;
  if (attachment.kind !== "image" || typeof attachment.data !== "string" || !/^(?:[A-Za-z0-9+/]{4})*(?:[A-Za-z0-9+/]{2}==|[A-Za-z0-9+/]{3}=)?$/.test(attachment.data)) return false;
  return ["image/png", "image/jpeg", "image/webp", "image/gif"].includes(attachment.mediaType || "") && attachment.data.length <= Math.ceil((20 * 1024 * 1024) / 3) * 4 && (attachment.promptText === undefined || typeof attachment.promptText === "string" && attachment.promptText.length <= 5 * 1024 * 1024);
}

function validNewSectionAttachmentSet(value: unknown): value is NewSectionAttachment[] {
  if (!Array.isArray(value) || value.length > 20 || !value.every(validNewSectionAttachment)) return false;
  const images = value.filter((attachment) => attachment.kind === "image");
  const office = value.filter((attachment): attachment is Extract<NewSectionAttachment, { kind: "office" }> => attachment.kind === "office");
  const officeBytes = office.reduce((total, attachment) => total + Math.floor(attachment.data.length * 3 / 4), 0);
  const textBytes = value.reduce((total, attachment) => total + (attachment.kind === "text" ? new TextEncoder().encode(attachment.text).byteLength : attachment.kind === "image" && attachment.promptText ? new TextEncoder().encode(attachment.promptText).byteLength : 0), 0);
  return images.length <= 4 && images.reduce((total, attachment) => total + Math.floor(attachment.data.length * 3 / 4), 0) <= 20 * 1024 * 1024 && office.length <= 8 && officeBytes <= 20 * 1024 * 1024 && textBytes <= 5 * 1024 * 1024;
}

export type NewSectionOperationStatus = { state: "unknown" | "in-progress" | "response-stored" | "not-accepted" | "session-reserved"; httpStatus?: number; id?: string; cwd?: string; requestId?: string };
export type NewSectionSubmitResult = { state: "submitted" | "rejected" | "unknown"; record: NewSectionRecovery; sessionId?: string };
export type NewSectionSubmitOps = {
  render(draft: NewSectionDraft): Promise<string>;
  createSession(body: { title: string; model: string; workspaceType?: "temporary"; cwd?: string }, key: string): Promise<{ id: string; cwd: string }>;
  sendPrompt(prompt: { sessionId: string; cwd: string; prompt: string; mode: string; effort: string; images?: string[]; inlineImages?: Array<{ name: string; data: string }>; agentName?: string; goal?: string; done?: string; maxTurns?: number }, key: string): Promise<void>;
  status(operation: "create-session" | "prompt", key: string): Promise<NewSectionOperationStatus>;
  persist(record: NewSectionRecovery): Promise<unknown>;
  remove(record: NewSectionRecovery): Promise<void>;
  newKey(): string;
  now(): string;

  sleep?(ms: number): Promise<void>;
};

function statusWithRetry(ops: NewSectionSubmitOps, operation: "create-session" | "prompt", key: string) {
  return retryTransient(() => ops.status(operation, key), ops.sleep ? { sleep: (ms) => ops.sleep!(ms) } : {});
}

function successful(status: NewSectionOperationStatus) {
  return status.state === "response-stored" && status.httpStatus !== undefined && status.httpStatus >= 200 && status.httpStatus < 300;
}

function diagnosticForError(error: unknown, stage: NewSectionDiagnostic["stage"], at: string): NewSectionDiagnostic {
  const value = error && typeof error === "object" ? error as { status?: unknown; payload?: unknown; requestId?: unknown } : {};
  const payload = value.payload && typeof value.payload === "object" ? value.payload as { title?: unknown } : {};
  const errorCode = typeof payload.title === "string" && /^[a-zA-Z0-9_.-]{1,64}$/.test(payload.title) ? payload.title : undefined;
  const requestId = typeof value.requestId === "string" && /^[a-zA-Z0-9-]{1,64}$/.test(value.requestId) ? value.requestId : undefined;
  const httpStatus = typeof value.status === "number" && Number.isInteger(value.status) && value.status >= 100 && value.status <= 599 ? value.status : undefined;
  return { stage, outcome: stage === "session-create" ? "request-failed" : "status-unavailable", at, ...(httpStatus === undefined ? {} : { httpStatus }), ...(errorCode ? { errorCode } : {}), ...(requestId ? { requestId } : {}) };
}

function withDiagnostic(record: NewSectionRecovery, diagnostic: NewSectionDiagnostic): NewSectionDiagnostic[] {
  return [...(record.diagnostics || []), diagnostic].slice(-8);
}

export async function submitNewSectionSafely(record: NewSectionRecovery, ops: NewSectionSubmitOps): Promise<NewSectionSubmitResult> {
  if (!newSectionMayStart(record)) return { state: "unknown", record };
  const goalPlan = normalizeGoalPlan(record.draft);
  const validationError = goalPlanError(goalPlan);
  if (validationError) throw new Error(`invalid bounded goal settings: ${validationError}`);
  const goalRequest = goalPlanRequest(goalPlan);
  await ops.persist(record);
  if (record.draft.files.trim() && !record.projectPath) throw new Error("Project file attachments require a project workspace.");
  const renderedPrompt = await ops.render(record.draft);
  const images = newSectionAttachmentPaths(record.draft.files).filter((path) => /\.(?:png|jpe?g|webp|gif)$/i.test(path));
  const inlineImages = (record.draft.attachments || []).filter((attachment) => attachment.kind === "image");
  const imageBytes = inlineImages.reduce((total, image) => total + Math.floor(image.data.length * 3 / 4), 0);
  if (images.length + inlineImages.length > 4) throw new Error("At most 4 images can be attached to the first message.");
  if (imageBytes > 20 * 1024 * 1024) throw new Error("Inline images exceed the 20 MiB total recovery limit.");
  const createBody = {
    title: record.draft.text.trim().slice(0, 60),
    model: record.draft.model,
    ...(record.projectPath ? { cwd: record.projectPath } : { workspaceType: "temporary" as const }),
  };
  const startedAt = ops.now();
  const creating: NewSectionRecovery = {
    ...record,
    phase: "creating-session",
    createRequest: { key: ops.newKey(), startedAt, signature: JSON.stringify(createBody), renderedPrompt },
    firstPrompt: { key: ops.newKey(), startedAt: "", originalText: record.draft.text, renderedPrompt, mode: record.draft.mode, effort: record.draft.effort, agentName: record.draft.agentName || "", sessionId: "", images, goal: goalRequest.goal, done: goalRequest.done, maxTurns: goalRequest.maxTurns, autoContinue: goalPlan.autoContinue },
    warning: undefined,
  };
  await ops.persist(creating);
  let createdSession: { id: string; cwd: string } | null = null;
  try {
    createdSession = await ops.createSession(createBody, creating.createRequest!.key);
  } catch (createError) {
    const createDiagnostic = diagnosticForError(createError, "session-create", ops.now());
    if (!newSectionOutcomeExpired(creating.createRequest!.startedAt, Date.parse(ops.now()))) {
      try {
        const status = await statusWithRetry(ops, "create-session", creating.createRequest!.key);
        if (successful(status) && status.id && status.cwd) createdSession = { id: status.id, cwd: status.cwd };
        else if (status.state === "not-accepted") {
          const statusDiagnostic: NewSectionDiagnostic = { stage: "create-status", outcome: "not-accepted", at: ops.now(), ...(status.requestId && /^[a-zA-Z0-9-]{1,64}$/.test(status.requestId) ? { requestId: status.requestId } : {}) };
          const rejected: NewSectionRecovery = { ...creating, workspace: `pending:${creating.sectionId}`, draft: { ...creating.draft, cwd: creating.projectPath || "" }, phase: "draft", createRequest: undefined, firstPrompt: undefined, diagnostics: [...withDiagnostic(creating, createDiagnostic), statusDiagnostic].slice(-8), warning: "The server confirmed that no session was created. Review the draft and submit again." };
          await ops.persist(rejected);
          return { state: "rejected", record: rejected };
        }
        else if (status.state === "response-stored" && status.httpStatus !== undefined && status.httpStatus >= 400 && status.httpStatus < 500) {
          const rejected: NewSectionRecovery = { ...creating, phase: "draft", createRequest: undefined, firstPrompt: undefined, draft: { ...creating.draft, cwd: creating.projectPath || "" }, diagnostics: withDiagnostic(creating, { ...createDiagnostic, stage: "create-status", outcome: "unknown", httpStatus: status.httpStatus, at: ops.now() }), warning: "The server rejected session creation. Review the section before submitting again." };
          await ops.persist(rejected);
          return { state: "rejected", record: rejected };
        }
        else if (status.state === "session-reserved") {
          const statusDiagnostic: NewSectionDiagnostic = { stage: "create-status", outcome: "session-reserved", at: ops.now(), ...(status.requestId && /^[a-zA-Z0-9-]{1,64}$/.test(status.requestId) ? { requestId: status.requestId } : {}) };
          const unknown: NewSectionRecovery = { ...creating, phase: "needs-verification", diagnostics: [...withDiagnostic(creating, createDiagnostic), statusDiagnostic].slice(-8), warning: "A session was reserved, but its creation response is missing. Check its workspace before continuing." };
          await ops.persist(unknown);
          return { state: "unknown", record: unknown };
        } else {
          const statusDiagnostic: NewSectionDiagnostic = { stage: "create-status", outcome: "unknown", at: ops.now(), ...(status.requestId && /^[a-zA-Z0-9-]{1,64}$/.test(status.requestId) ? { requestId: status.requestId } : {}) };
          const unknown: NewSectionRecovery = { ...creating, phase: "needs-verification", diagnostics: [...withDiagnostic(creating, createDiagnostic), statusDiagnostic].slice(-8), warning: "Session creation has no confirmed result. Automatic creation is stopped." };
          await ops.persist(unknown);
          return { state: "unknown", record: unknown };
        }
      } catch (statusError) {
        const unknown: NewSectionRecovery = { ...creating, phase: "needs-verification", diagnostics: [...withDiagnostic(creating, createDiagnostic), diagnosticForError(statusError, "create-status", ops.now())].slice(-8), warning: "Session creation status could not be verified. Automatic creation is stopped." };
        await ops.persist(unknown);
        return { state: "unknown", record: unknown };
      }
    }
    if (!createdSession) {
      const unknown: NewSectionRecovery = { ...creating, phase: "needs-verification", diagnostics: withDiagnostic(creating, createDiagnostic), warning: "Session creation has no confirmed result. Automatic creation is stopped." };
      await ops.persist(unknown);
      return { state: "unknown", record: unknown };
    }
  }
  if (!createdSession && !newSectionOutcomeExpired(creating.createRequest!.startedAt, Date.parse(ops.now()))) {
    try {
      const status = await statusWithRetry(ops, "create-session", creating.createRequest!.key);
      if (successful(status) && status.id && status.cwd) createdSession = { id: status.id, cwd: status.cwd };
    } catch {}
  }
  if (!createdSession) {
    const unknown: NewSectionRecovery = { ...creating, phase: "needs-verification", warning: "Session creation did not return a verifiable session ID. Automatic creation is stopped." };
    await ops.persist(unknown);
    return { state: "unknown", record: unknown };
  }
  const created: NewSectionRecovery = {
    ...creating,
    workspace: createdSession.cwd,
    draft: { ...creating.draft, cwd: createdSession.cwd },
    phase: "session-created",
    firstPrompt: { ...creating.firstPrompt!, sessionId: createdSession.id },
  };
  await ops.persist(created);
  return sendNewSectionFirstPrompt(created, ops);
}

export async function sendNewSectionFirstPrompt(record: NewSectionRecovery, ops: NewSectionSubmitOps): Promise<NewSectionSubmitResult> {
  const prepared = record.firstPrompt;
  if (!prepared?.sessionId || record.phase !== "session-created") return { state: "unknown", record };
  const sending: NewSectionRecovery = { ...record, phase: "sending-first-prompt", firstPrompt: { ...prepared, startedAt: ops.now() }, warning: undefined };
  await ops.persist(sending);
  try {
  await ops.sendPrompt({ sessionId: prepared.sessionId, cwd: record.workspace, prompt: prepared.renderedPrompt, mode: prepared.mode, effort: prepared.effort, images: prepared.images || [], inlineImages: (record.draft.attachments || []).filter((attachment): attachment is Extract<NewSectionAttachment, { kind: "image" }> => attachment.kind === "image").map(({ name, data }) => ({ name, data })), agentName: prepared.agentName || "", goal: prepared.goal || "", done: prepared.done || "", maxTurns: prepared.maxTurns || 1 }, prepared.key);
  } catch {
    if (!newSectionOutcomeExpired(sending.firstPrompt!.startedAt, Date.parse(ops.now()))) {
      try {
        if (successful(await statusWithRetry(ops, "prompt", prepared.key))) {
          await ops.remove(sending);
          return { state: "submitted", record: sending, sessionId: prepared.sessionId };
        }
      } catch {}
    }
    const unknown: NewSectionRecovery = { ...sending, phase: "needs-verification", warning: "The first message may have reached the server. Review server state before any further send; automatic replay is disabled." };
    await ops.persist(unknown);
    return { state: "unknown", record: unknown, sessionId: prepared.sessionId };
  }
  await ops.remove(sending);
  return { state: "submitted", record: sending, sessionId: prepared.sessionId };
}

export type NewSectionRecoveryConflict = { sectionId: string; warning: string };
export type NewSectionRecoveryEntry = { id: string; workspace: string; record: NewSectionRecovery; updatedAt?: string };

function operationStage(record: NewSectionRecovery) {
  if (record.firstPrompt?.sessionId) return record.phase === "needs-verification" ? 5 : record.phase === "sending-first-prompt" ? 4 : 3;
  if (record.phase === "needs-verification") return 2;
  if (record.phase === "creating-session") return 1;
  return 0;
}

function sameNewSectionOperation(left: NewSectionRecovery, right: NewSectionRecovery) {
  const sameDraft = sameNewSectionDraft(left.draft, right.draft);
  const sameProject = left.projectPath === right.projectPath;
  const sameCreate = left.createRequest?.key === right.createRequest?.key && left.createRequest?.signature === right.createRequest?.signature && left.createRequest?.renderedPrompt === right.createRequest?.renderedPrompt;
  const samePrompt = left.firstPrompt?.key === right.firstPrompt?.key && left.firstPrompt?.originalText === right.firstPrompt?.originalText && left.firstPrompt?.renderedPrompt === right.firstPrompt?.renderedPrompt && left.firstPrompt?.mode === right.firstPrompt?.mode && left.firstPrompt?.effort === right.firstPrompt?.effort && (left.firstPrompt?.agentName || "") === (right.firstPrompt?.agentName || "") && (left.firstPrompt?.goal || "") === (right.firstPrompt?.goal || "") && (left.firstPrompt?.done || "") === (right.firstPrompt?.done || "") && (left.firstPrompt?.maxTurns || 1) === (right.firstPrompt?.maxTurns || 1) && (left.firstPrompt?.autoContinue || false) === (right.firstPrompt?.autoContinue || false) && (!left.firstPrompt?.sessionId || !right.firstPrompt?.sessionId || left.firstPrompt.sessionId === right.firstPrompt.sessionId);
  return sameDraft && sameProject && sameCreate && samePrompt;
}

export async function listNewSectionRecovery(server: string): Promise<{ entries: Array<{ id: string; workspace: string; record: NewSectionRecovery }>; conflicts: NewSectionRecoveryConflict[] }> {
  const stored = await listRecoveryDrafts(server, "", "new-section") as unknown as StoredRecovery[];
  const unreadable = new Set<string>();
  const decoded = stored.flatMap((entry) => {
    const match = /^new-sections\/([a-zA-Z0-9-]{1,80})\.json$/.exec(entry.path);
    if (!match) throw new Error("Secure new-section recovery identity is invalid.");
    const record = decodeNewSectionRecovery(entry.draft, entry.workspace, match[1]);
    if (!record) {
      unreadable.add(match[1]);
      return [];
    }
    return [{ id: entry.id, workspace: entry.workspace, record, updatedAt: entry.updatedAt }];
  });
  const grouped = new Map<string, typeof decoded>();
  for (const entry of decoded) grouped.set(entry.record.sectionId, [...(grouped.get(entry.record.sectionId) || []), entry]);
  const entries: Array<{ id: string; workspace: string; record: NewSectionRecovery }> = [];
  const conflicts: NewSectionRecoveryConflict[] = [...unreadable].map((sectionId) => ({ sectionId, warning: "This recovery record cannot be read. It was kept, and only this section is locked." }));
  for (const [sectionId, candidates] of grouped) {
    if (unreadable.has(sectionId)) continue;
    const sameOperation = candidates.every((candidate) => sameNewSectionOperation(candidates[0].record, candidate.record));
    if (!sameOperation) {
      conflicts.push({ sectionId, warning: "Conflicting encrypted recovery records were retained. This section is locked until the records can be reviewed safely." });
      continue;
    }
    candidates.sort((a, b) => operationStage(b.record) - operationStage(a.record) || Date.parse(b.updatedAt || "") - Date.parse(a.updatedAt || ""));
    const selected = candidates[0];
    const stableWorkspace = `pending:${sectionId}`;
    let stableId: { id: string };
    try {
      stableId = await saveNewSectionRecovery(server, selected.record);
    } catch {
      conflicts.push({ sectionId, warning: "Matching encrypted recovery records were retained because stable recovery could not be saved. This section is locked until recovery is available." });
      continue;
    }
    for (const candidate of candidates) {
      if (candidate.id !== stableId.id) {
        try { await deleteNewSectionRecovery(candidate.id); } catch {}
      }
    }
    entries.push({ id: stableId.id, workspace: stableWorkspace, record: selected.record });
  }
  return { entries, conflicts };
}

export async function saveNewSectionRecovery(server: string, record: NewSectionRecovery) {
  return saveRecoveryDraft({ kind: "new-section", server, workspace: `pending:${record.sectionId}`, path: newSectionRecoveryPath(record.sectionId), base: "", etag: "new-section-v1", draft: encodeNewSectionRecovery(record) });
}

export function newSectionWorkspaceIdentity(draft: NewSectionDraft, sectionId: string) {
  return draft.cwd.startsWith("pending:") ? draft.cwd : `pending:${sectionId}`;
}

export function newSectionAttachmentPaths(value: string) {
  const prefix = "new-section-files:v1:";
  if (value.startsWith(prefix)) {
    try {
      const parsed: unknown = JSON.parse(value.slice(prefix.length));
      if (Array.isArray(parsed) && parsed.every((path) => typeof path === "string")) return [...new Set(parsed.map((path) => path.trim()).filter(Boolean))];
    } catch { return []; }
    return [];
  }
  return [...new Set(value.split(/[\r\n,]+/).map((path) => path.trim()).filter(Boolean))];
}

export function encodeNewSectionAttachmentPaths(paths: string[]) {
  return `new-section-files:v1:${JSON.stringify([...new Set(paths)])}`;
}

export function isSafeNewSectionAttachmentPath(path: string) {
  return path.length <= 4096 && !path.startsWith("/") && !/^[a-zA-Z]:/.test(path) && !/[\\\0\r\n]/.test(path) && path.split("/").every((part) => part && part !== "." && part !== "..");
}

export function deleteNewSectionRecovery(id: string) {
  return deleteRecoveryDraft(id, "new-section");
}

