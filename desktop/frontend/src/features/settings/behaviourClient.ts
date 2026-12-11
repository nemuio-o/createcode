import { APIError, request } from "../../api";
import {
  headerValue,
  parseBehaviourSettings,
  settingsPath,
  type BehaviourSettings,
} from "./behaviourModel";

export type SettingsSnapshot = { value: BehaviourSettings; etag: string; raw: unknown };

/** Reads GET /api/v1/settings and keeps the raw body for source hints. */
export async function loadBehaviourSettings(cwd: string, signal?: AbortSignal): Promise<SettingsSnapshot> {
  const response = await request(settingsPath(cwd), "GET", undefined, undefined, signal);
  const raw = response.body ? JSON.parse(response.body) : {};
  return {
    value: parseBehaviourSettings(raw),
    etag: headerValue(response.headers, "ETag"),
    raw,
  };
}

export type SaveOutcome =
  | { kind: "saved"; snapshot: SettingsSnapshot }
  | { kind: "conflict"; latest: SettingsSnapshot }
  | { kind: "uncertain"; message: string };

/**
 * PUTs only the changed behaviour fields with If-Match. A 412 reloads the
 * latest settings and returns them so the caller can keep the user's edits.
 */
export async function saveBehaviourSettings(
  cwd: string,
  etag: string,
  changes: Partial<BehaviourSettings>,
): Promise<SaveOutcome> {
  if (!etag) throw new APIError("The server did not return a settings version. Reload settings before saving.", 428);
  try {
    const response = await request(settingsPath(cwd), "PUT", changes, { "If-Match": etag, "Idempotency-Key": crypto.randomUUID() });
    const raw = response.body ? JSON.parse(response.body) : {};
    return {
      kind: "saved",
      snapshot: { value: parseBehaviourSettings(raw), etag: headerValue(response.headers, "ETag"), raw },
    };
  } catch (error) {
    if (error instanceof APIError && error.status === 412) {
      return { kind: "conflict", latest: await loadBehaviourSettings(cwd) };
    }
    if (!(error instanceof APIError) || error.reachable === false) {
      return { kind: "uncertain", message: error instanceof Error ? error.message : String(error) };
    }
    throw error;
  }
}
