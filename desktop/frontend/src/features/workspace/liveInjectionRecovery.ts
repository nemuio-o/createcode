import { deleteRecoveryDraft, listRecoveryDrafts, saveRecoveryDraft } from "./draftRecovery";

export const LIVE_INJECTION_IDEMPOTENCY_TTL_MS = 24 * 60 * 60 * 1000;
export type LiveInjectionRecovery = {
  version: 1;
  sessionID: string;
  runID: string;
  text: string;
  key: string;
  startedAt: string;
};
export type LiveInjectionRecoveryEntry = {
  id: string;
  workspace: string;
  path: string;
  record: LiveInjectionRecovery;
  updatedAt?: string;
};

type StoredRecovery = { id: string; workspace: string; path: string; draft: string; updatedAt?: string };

export function liveInjectionRecoveryPath(key: string) {
  if (!/^[a-zA-Z0-9_-]{1,200}$/.test(key)) throw new Error("invalid live-injection identity");
  return `live-injections/${key}.json`;
}

export function encodeLiveInjectionRecovery(record: LiveInjectionRecovery) {
  return JSON.stringify(record);
}

export function decodeLiveInjectionRecovery(value: string, workspace: string, path: string): LiveInjectionRecovery | null {
  try {
    const record = JSON.parse(value) as Partial<LiveInjectionRecovery>;
    if (record.version !== 1 || typeof record.sessionID !== "string" || !record.sessionID || typeof record.runID !== "string" || !record.runID || typeof record.text !== "string" || !record.text.trim() || typeof record.key !== "string" || !record.key || typeof record.startedAt !== "string" || !Number.isFinite(Date.parse(record.startedAt)) || workspace !== `session:${record.sessionID}` || path !== liveInjectionRecoveryPath(record.key)) return null;
    if (new TextEncoder().encode(record.text).byteLength > 1 << 20) return null;
    return record as LiveInjectionRecovery;
  } catch {
    return null;
  }
}

export function liveInjectionOutcomeExpired(startedAt: string, now = Date.now()) {
  const started = Date.parse(startedAt);
  return !Number.isFinite(started) || now - started >= LIVE_INJECTION_IDEMPOTENCY_TTL_MS;
}

export async function listLiveInjectionRecovery(server: string): Promise<LiveInjectionRecoveryEntry[]> {
  const stored = await listRecoveryDrafts(server, "", "live-injection") as unknown as StoredRecovery[];
  return stored.map((entry) => {
    const record = decodeLiveInjectionRecovery(entry.draft, entry.workspace, entry.path);
    if (!record) throw new Error("A secure live-injection recovery record is damaged or unsupported.");
    return { id: entry.id, workspace: entry.workspace, path: entry.path, record, updatedAt: entry.updatedAt };
  });
}

export function saveLiveInjectionRecovery(server: string, record: LiveInjectionRecovery) {
  const path = liveInjectionRecoveryPath(record.key);
  return saveRecoveryDraft({ kind: "live-injection", server, workspace: `session:${record.sessionID}`, path, base: "", etag: "live-injection-v1", draft: encodeLiveInjectionRecovery(record) });
}

export function deleteLiveInjectionRecovery(id: string) {
  return deleteRecoveryDraft(id, "live-injection");
}
