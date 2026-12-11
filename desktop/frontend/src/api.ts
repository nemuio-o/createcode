export type Connection = {
  connected: boolean;
  configured?: boolean;
  baseURL: string;
  localPipe?: boolean;
  localPipeAvailable?: boolean;
  recoveryScope?: string;
  /** True when the UI is served by `createcode serve --web` instead of the desktop shell. */
  web?: boolean;
  /** Per-session CSRF token returned only by the web server; never stored outside memory. */
  csrfToken?: string;
  /** How the web browser session was started: "token", "pairing", or "tailscale". */
  via?: string;
  errorCode?: "authentication_required" | "server_unavailable" | "unexpected_response";
  upstreamStatus?: number;
  error?: string;
};
export type DiagnosticEntry = {
  at: string;
  kind: "api" | "server";
  source?: "desktop" | "server";
  inProgress?: boolean;
  requestId?: string;
  method?: string;
  path?: string;
  status?: number;
  durationMs?: number;
  requestBytes?: number;
  responseBytes?: number;
  requestBody?: string;
  responseBody?: string;
  truncated?: boolean;
  message?: string;
};
export type Diagnostics = {
  enabled: boolean;
  entries: DiagnosticEntry[];
  serverAvailable?: boolean;
  serverEnabled?: boolean;
};
type DiagnosticsPayload = Omit<Diagnostics, "entries"> & { entries?: DiagnosticEntry[] | null };
export type Session = {
  id: string;
  title: string;
  cwd: string;
  model: string;
  mode: string;
  pinned: boolean;
  archived: boolean;
  updated_at: number;
};
export type Project = { path: string; name: string; sessions: number; favorite?: boolean; created_at?: number; last_used?: number };
export type Run = {
  ID: string;
  SessionID: string;
  ParentRunID?: string;
  Kind?: string;
  AgentName?: string;
  Status: string;
  Prompt: string;
  Goal?: string;
  DoneCmd?: string;
  StopReason?: string;
  MaxTurns?: number;
  /** Wall-clock limit in milliseconds recorded when the run was admitted; 0 or absent means none. */
  TimeoutMS?: number;
  CWD: string;
  Error: string;
  CreatedAt?: number;
  UpdatedAt: number;
  EndedAt?: number;
};
export type RunIntent = {
  id: string;
  run_id: string;
  session_id: string;
  tool: string;
  outcome: string;
  started_at: number;
  ended_at: number;
};
export type RunDetail = {
  run: Run;
  intents: RunIntent[] | null;
  duration_ms: number;
  pending: number;
  tool_counts: Record<string, number>;
  children?: ChildRunSummary[];
  children_truncated?: boolean;
  /** Whether the run can be resumed now and, if not, why (C3). Older servers omit it. */
  resume?: RunResume;
  /** Whether the failed run can be retried from the failed step and, if not, why. Older servers omit it. */
  retry?: RunRetry;
};
export type RunRetry = {
  eligible: boolean;
  reason?: string;
  retried_run_id?: string;
  failed_tool?: string;
};
/** GET /runs/limits. defaultTimeoutSeconds is 0 when the server sets no limit. */
export type RunLimits = { defaultTimeoutSeconds: number; maxTimeoutSeconds: number };
/** GET /inject: instructions the active run accepted that the model has not read yet. */
export type QueuedInstructions = { runID: string; session: string; pending: string[] | null };
export type RunResume = {
  eligible: boolean;
  reason?: string;
  resumed_run_id?: string;
};
export type UnknownRun = {
  RunID: string;
  SessionID: string;
  Status: string;
  Tools?: string[] | null;
};
export type ChildRunSummary = {
  id: string;
  agent_name?: string;
  status: string;
  prompt?: string;
  prompt_truncated?: boolean;
  error?: string;
  error_truncated?: boolean;
  response?: string;
  response_truncated?: boolean;
  created_at: number;
  updated_at: number;
  ended_at?: number;
};
export type Notice = {
  id: number;
  session: string;
  type: string;
  payload: string;
  created_at: number;
  read_at: number;
  /** Older servers and migrated legacy rows may omit classification metadata. */
  category?: string;
  severity?: string;
  incident_id?: string;
  opened_at?: number;
  resolved_at?: number;
  /** Set only by an explicit user action linking distinct run-failure incidents. */
  correlation_id?: string;
};
/** Facts the server recorded about one message (C1). Absent when there is nothing to say. */
export type MessageMeta = {
  finish_reason?: string;
  uncertain?: Array<{ code: "truncated" | "filtered" | "tool_failed" | string }>;
  is_error?: boolean;
  exit_code?: number;
};
export type StoredMessage = {
  Seq: number;
  Attachments?: string[];
  Meta?: MessageMeta;
  Message: {
    role: string;
    content: string;
    name?: string;
    tool_call_id?: string;
    tool_calls?: Array<{ id: string; type: string; function: { name: string; arguments: string } }>;
  };
};
export type Approval = {
  id: string;
  run_id: string;
  session: string;
  tool: string;
  args: string;
  status: string;
	reason_code?: string;
	requested_at?: number;
	expires_at?: number;
	decided_at?: number;
};
/** An ask_user request waiting for the user (C2). */
export type QuestionOption = { label: string; description?: string };
export type AskQuestion = { question: string; header?: string; options?: QuestionOption[]; allow_custom?: boolean; multi_select?: boolean };
export type PendingQuestion = {
  id: string;
  session: string;
  run_id?: string;
  status?: string;
  questions: AskQuestion[];
  created_at: number;
  expires_at?: number;
};
export type EventRow = {
  id: number;
  session: string;
  type: string;
  payload: string;
  ts: number;
};
export type Change = { status: string; path: string };
/** One local day of GET /usage?bucket=day. cost is null when a model used that day has no price. */
export type UsageDay = { day: string; input_tokens: number; output_tokens: number; unknown: number; cost: number | null; pricing_source?: string };
/** GET /usage?bucket=day&days=N. Days before recording_since are not returned; recording_since is "" when nothing is recorded. */
export type UsageDaily = { bucket: "day"; recording_since: string; days: UsageDay[] };
export class APIError extends Error {
  constructor(
    message: string,
    public status: number,
    public payload?: Record<string, unknown>,
    public reachable?: boolean,
    public requestId?: string,
  ) {
    super(message);
  }
}
export function isNotGitRepository(error: unknown) {
  return (
    error instanceof APIError &&
    error.status === 400 &&
    error.payload?.title === "not a git repository"
  );
}
// The web server binds a CSRF token to the browser session and returns it in
// the connection response body (not a readable cookie, which other loopback
// ports could read). The desktop shell never sends one, so this stays empty.
let csrfToken = "";
/** Headers that every state-changing /desktop-api call carries. */
export function desktopApiHeaders(method = "GET", headers: HeadersInit = {}): HeadersInit {
  const upper = method.toUpperCase();
  if (!csrfToken || upper === "GET" || upper === "HEAD") return headers;
  return { ...(headers as Record<string, string>), "X-CreateCode-CSRF": csrfToken };
}
async function bridge<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch("/desktop-api/" + path, {
    ...init,
    headers: desktopApiHeaders(init?.method, init?.headers),
  });
  const raw = await response.text();
  let value;
  try {
    value = raw ? JSON.parse(raw) : {};
  } catch {
    throw new APIError(
      raw || "Desktop connection unavailable",
      response.status,
      undefined,
      false,
    );
  }
  if (!response.ok)
    throw new APIError(
      value.detail || value.error || "Desktop connection unavailable",
      response.status,
      undefined,
      false,
    );
  if (path === "connection") csrfToken = typeof value.csrfToken === "string" ? value.csrfToken : "";
  return value as T;
}
export const connection = () => bridge<Connection>("connection");
function mergeDiagnostics(local: DiagnosticsPayload, server?: DiagnosticsPayload): Diagnostics {
  const entries = [
    ...(Array.isArray(local.entries) ? local.entries : []),
    ...(Array.isArray(server?.entries) ? server.entries : []).map((entry) => ({ ...entry, source: entry.source || "server" as const })),
  ].sort((a, b) => Date.parse(a.at) - Date.parse(b.at)).slice(-1000);
  return {
    enabled: local.enabled,
    entries,
    serverAvailable: server !== undefined,
    ...(server ? { serverEnabled: server.enabled } : {}),
  };
}
export async function diagnostics(): Promise<Diagnostics> {
  let local = await bridge<DiagnosticsPayload>("diagnostics");
  try {
    return mergeDiagnostics(local, await json<DiagnosticsPayload>("/diagnostics/requests"));
  } catch {
    local = await bridge<DiagnosticsPayload>("diagnostics");
    return mergeDiagnostics(local);
  }
}
export async function setDiagnostics(enabled: boolean): Promise<Diagnostics> {
  await bridge<DiagnosticsPayload>("diagnostics", {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ enabled }),
  });
  try {
    const server = await json<DiagnosticsPayload>("/diagnostics/requests", "PUT", { enabled });
    const local = await bridge<DiagnosticsPayload>("diagnostics");
    return mergeDiagnostics(local, server);
  } catch {
    const local = await bridge<DiagnosticsPayload>("diagnostics");
    return mergeDiagnostics(local);
  }
}
export const connect = (baseURL: string, token: string, useLocalPipe = false) =>
  bridge<Connection>("connection", {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ baseURL, token, useLocalPipe }),
  });
export async function request(
  path: string,
  method = "GET",
  body?: unknown,
  headers: Record<string, string> = {},
  signal?: AbortSignal,
  expectedOrigin?: string,
) {
  const requestId = crypto.randomUUID();
  let response: { status: number; body: string; headers: Record<string, string> };
  try {
    response = await bridge<{
      status: number;
      body: string;
      headers: Record<string, string>;
    }>("request", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({
      method,
      path: "/api/v1" + path,
      ...(expectedOrigin ? { expectedOrigin } : {}),
      ...(body !== undefined
        ? { body: typeof body === "string" ? body : JSON.stringify(body) }
        : {}),
      headers: {
        ...(body !== undefined ? { "Content-Type": "application/json" } : {}),
        ...(method !== "GET" ? { "Idempotency-Key": crypto.randomUUID() } : {}),
        "X-Request-Id": requestId,
        ...headers,
      },
    }),
    signal,
    });
  } catch (error) {
    if (error instanceof APIError) throw new APIError(error.message, error.status, error.payload, error.reachable, requestId);
    throw error;
  }
  if (response.status < 200 || response.status >= 300) {
    let payload: Record<string, unknown> | undefined;
    let message = response.body || `Request failed (${response.status})`;
    try {
      const problem = JSON.parse(response.body);
      payload = problem;
      message = problem.detail || problem.error || problem.title || message;
    } catch {
      /* Plain-text upstream errors remain readable. */
    }
    throw new APIError(message, response.status, payload, true, response.headers["X-Request-Id"] || requestId);
  }
  return response;
}

export type BackupVerification = { ok: true; bytes: number; sha256: string };
export async function verifyDatabaseBackup(file: File): Promise<BackupVerification> {
  let response: Response;
  try {
    response = await fetch("/desktop-api/backup/verify", {
      method: "POST",
      headers: { "Content-Type": "application/vnd.sqlite3" },
      body: file,
    });
  } catch (error) {
    throw new APIError(error instanceof Error ? error.message : "Backup verification could not reach the desktop bridge.", 0, undefined, false);
  }
  const raw = await response.text();
  let payload: Record<string, unknown> | undefined;
  try { payload = raw ? JSON.parse(raw) as Record<string, unknown> : undefined; }
  catch { /* Keep the plain response below. */ }
  if (!response.ok) {
    const message = payload?.detail || payload?.error || payload?.title || raw || `Backup verification failed (${response.status})`;
    throw new APIError(String(message), response.status, payload, true, response.headers.get("X-Request-Id") || undefined);
  }
  if (payload?.ok !== true || payload.bytes !== file.size || typeof payload.sha256 !== "string" || !/^[a-f0-9]{64}$/i.test(payload.sha256)) {
    throw new APIError("The server returned an incomplete backup verification result.", 502, payload, true);
  }
  return { ok: true, bytes: payload.bytes as number, sha256: payload.sha256 };
}

export type BackupRestoreResult = { restored: string; bytes: number; sha256: string };
export async function restoreDatabaseBackup(file: File, destination: string, idempotencyKey: string): Promise<BackupRestoreResult> {
  const query = new URLSearchParams({ dest: destination, confirm: "true" });
  let response: Response;
  try {
    response = await fetch(`/desktop-api/backup/restore?${query.toString()}`, {
      method: "POST",
      headers: { "Content-Type": "application/vnd.sqlite3", "Idempotency-Key": idempotencyKey },
      body: file,
    });
  } catch (error) {
    throw new APIError(error instanceof Error ? error.message : "Backup restore could not reach the desktop bridge.", 0, undefined, false);
  }
  const raw = await response.text();
  let payload: Record<string, unknown> | undefined;
  try { payload = raw ? JSON.parse(raw) as Record<string, unknown> : undefined; }
  catch { /* Keep the plain response below. */ }
  if (!response.ok) {
    const message = payload?.detail || payload?.error || payload?.title || raw || `Backup restore failed (${response.status})`;
    throw new APIError(String(message), response.status, payload, true, response.headers.get("X-Request-Id") || undefined);
  }
  if (payload?.restored !== destination || payload.bytes !== file.size || typeof payload.sha256 !== "string" || !/^[a-f0-9]{64}$/i.test(payload.sha256)) {
    throw new APIError("The server returned an incomplete backup restore result.", 502, payload, true);
  }
  return { restored: payload.restored as string, bytes: payload.bytes as number, sha256: payload.sha256 };
}

export async function json<T>(
  path: string,
  method = "GET",
  body?: unknown,
  headers?: Record<string, string>,
  signal?: AbortSignal,
  expectedOrigin?: string,
): Promise<T> {
  const result = await request(path, method, body, headers, signal, expectedOrigin);
  return result.body ? (JSON.parse(result.body) as T) : (undefined as T);
}
export async function items<T>(path: string, expectedOrigin?: string): Promise<T[]> {
  const all: T[] = [];
  const seen = new Set<string>();
  let current = path;
  for (let page = 0; page < 100; page++) {
    const result = await json<{ items: T[] | null; nextCursor?: string }>(
      current,
      "GET",
      undefined,
      undefined,
      undefined,
      expectedOrigin,
    );
    all.push(...(result.items || []));
    if (!result.nextCursor) return all;
    if (seen.has(result.nextCursor))
      throw new APIError(
        "The server repeated a page cursor. Refresh to retry loading the complete list.",
        502,
        undefined,
        true,
      );
    seen.add(result.nextCursor);
    const url = new URL(path, "http://desktop.invalid");
    url.searchParams.set("cursor", result.nextCursor);
    current = url.pathname + url.search;
  }
  throw new APIError(
    "The list exceeded 100 pages. Narrow your request to load the complete list.",
    413,
  );
}
export const query = (values: Record<string, string>) =>
  "?" + new URLSearchParams(values).toString();

