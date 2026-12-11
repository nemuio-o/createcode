import { APIError } from "../../api";

/**
 * Building blocks for "Branch from here": POST /sessions/{id}/fork copies the
 * conversation up to one message into a new session. The request needs an
 * Idempotency-Key so a retry cannot create two sessions.
 */
export function forkPath(sessionID: string): string {
  return `/sessions/${encodeURIComponent(sessionID)}/fork`;
}

export type ForkBody = { message: number };

/** The body names the message seq to copy through, inclusive. */
export function forkRequestBody(seq: number): ForkBody {
  return { message: seq };
}

export function forkHeaders(idempotencyKey: string): Record<string, string> {
  return { "Idempotency-Key": idempotencyKey };
}

/**
 * The server answers 409 while a run is active; the caller explains that the
 * current run must finish before the conversation can be branched.
 */
export function isForkConflict(error: unknown): boolean {
  return error instanceof APIError && error.status === 409;
}

export type ForkResult = { id: string };

/** A usable new-session id, or null when the response is malformed. */
export function forkedSessionID(result: unknown): string | null {
  if (!result || typeof result !== "object") return null;
  const id = (result as { id?: unknown }).id;
  return typeof id === "string" && id.trim() ? id : null;
}
