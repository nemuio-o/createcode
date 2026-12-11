import { APIError, request } from "../../api";
import type { UISettings } from "./HomeSettings";

export type SettingsConnection = { baseURL: string; epoch: number };
type Response = Awaited<ReturnType<typeof request>>;

export class SettingsConnectionChangedError extends Error {
  constructor() {
    super("The server connection changed while saving. Your edits are retained; review the current settings before saving again.");
  }
}

function assertCurrentConnection(startedOn: SettingsConnection, current: SettingsConnection) {
  if (startedOn.epoch !== current.epoch || startedOn.baseURL.replace(/\/+$/, "") !== current.baseURL.replace(/\/+$/, "")) {
    throw new SettingsConnectionChangedError();
  }
}

export async function saveSettingsOnConnection(
  value: UISettings,
  etag: string,
  startedOn: SettingsConnection,
  currentConnection: () => SettingsConnection,
  send: typeof request = request,
): Promise<{ kind: "saved"; response: Response } | { kind: "conflict"; latest: Response }> {
  assertCurrentConnection(startedOn, currentConnection());
  try {
    const response = await send("/ui/settings", "PUT", value, {
      "If-Match": etag,
      "Idempotency-Key": crypto.randomUUID(),
    });
    assertCurrentConnection(startedOn, currentConnection());
    return {
      kind: "saved",
      response,
    };
  } catch (error) {
    if (!(error instanceof APIError) || error.status !== 412) throw error;
    assertCurrentConnection(startedOn, currentConnection());
    const latest = await send("/ui/settings");
    assertCurrentConnection(startedOn, currentConnection());
    return { kind: "conflict", latest };
  }
}
