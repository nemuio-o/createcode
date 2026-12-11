export type RecoveryDraft = {
  version: number;
  id: string;
  server: string;
  workspace: string;
  path: string;
  base: string;
  etag: string;
  draft: string;
  updatedAt: string;
  kind?: "workspace" | "new-section" | "live-injection";
};

async function call<T>(url: string, init?: RequestInit): Promise<T> {
  const response = await fetch(url, {
    ...init,
    headers: { "Content-Type": "application/json", ...init?.headers },
    cache: "no-store",
  });
  if (!response.ok) throw new Error((await response.text()) || "Secure draft recovery is unavailable.");
  return response.status === 204 ? (undefined as T) : (await response.json()) as T;
}

export function listRecoveryDrafts(server: string, workspace: string, kind: "workspace" | "new-section" | "live-injection" = "workspace") {
  const query = new URLSearchParams({ server, workspace });
  return call<RecoveryDraft[]>(`${recoveryEndpoint(kind)}?${query}`);
}

export function saveRecoveryDraft(record: Omit<RecoveryDraft, "version" | "id" | "updatedAt">) {
  const endpoint = recoveryEndpoint(record.kind || "workspace");
  return call<{ id: string }>(endpoint, {
    method: "POST",
    body: JSON.stringify(record),
  });
}

export function deleteRecoveryDraft(id: string, kind: "workspace" | "new-section" | "live-injection" = "workspace") {
  const endpoint = recoveryEndpoint(kind);
  return call<void>(`${endpoint}?id=${encodeURIComponent(id)}`, { method: "DELETE" });
}

function recoveryEndpoint(kind: "workspace" | "new-section" | "live-injection") {
  if (kind === "new-section") return "/desktop-api/new-sections";
  if (kind === "live-injection") return "/desktop-api/live-injections";
  return "/desktop-api/drafts";
}

export function deleteRecoveryDraftFor(server: string, workspace: string, path: string) {
  const query = new URLSearchParams({ server, workspace, path });
  return call<void>(`/desktop-api/drafts?${query}`, { method: "DELETE" });
}
