import { APIError } from "../../api";

export function forkPath(sessionID: string): string {
  return `/sessions/${encodeURIComponent(sessionID)}/fork`;
}

export type ForkBody = { message: number };

export function forkRequestBody(seq: number): ForkBody {
  return { message: seq };
}

export function forkHeaders(idempotencyKey: string): Record<string, string> {
  return { "Idempotency-Key": idempotencyKey };
}

export function isForkConflict(error: unknown): boolean {
  return error instanceof APIError && error.status === 409;
}

export type ForkResult = { id: string };

export function forkedSessionID(result: unknown): string | null {
  if (!result || typeof result !== "object") return null;
  const id = (result as { id?: unknown }).id;
  return typeof id === "string" && id.trim() ? id : null;
}

