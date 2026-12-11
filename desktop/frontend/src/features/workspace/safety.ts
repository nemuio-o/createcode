export function draftKey(server: string, session: string) {
  return JSON.stringify([server, session]);
}

export type SaveState =
  | "saved"
  | "dirty"
  | "saving"
  | "retryable-error"
  | "auth-error"
  | "missing"
  | "conflict"
  | "rejected";

export function classifySaveFailure(status?: number): SaveState {
  if (status === 401 || status === 403) return "auth-error";
  if (status === 404) return "missing";
  if (status === 409 || status === 412) return "conflict";
  if (status === undefined || status === 0 || status === 408 || status === 429 || status >= 500)
    return "retryable-error";
  return "rejected";
}

export function nextSaveFailure(
  status: SaveState,
  retries: number,
  changedDuringSave: boolean,
) {
  if (changedDuringSave && status === "retryable-error")
    return { state: "dirty" as const, retries: 0 };
  if (status === "retryable-error")
    return { state: status, retries: Math.min(3, retries + 1) };
  return { state: status, retries: 0 };
}

export function canAutoSave(state: SaveState, retries: number) {
  return state === "dirty" || (state === "retryable-error" && retries < 3);
}

export function canManualSave(
  state: SaveState,
  isDirty: boolean,
  hasConflicts: boolean,
) {
  return state !== "saving" && state !== "missing" && isDirty && !hasConflicts;
}

export type ApiProbe = { ok: boolean; status?: number; reachable?: boolean };

export function classifyApiStatus(probes: ApiProbe[]) {
  const failures = probes.filter((probe) => !probe.ok);
  if (!failures.length) return "online" as const;
  if (failures.some(({ status }) => status === 401))
    return "auth-error" as const;
  if (
    failures.length === probes.length &&
    failures.every(({ status, reachable }) =>
      reachable === false || status === undefined || status === 0,
    )
  )
    return "offline" as const;
  return "partial" as const;
}

/** 408, 429 and 5xx: the server answered and will most likely answer again
 *  shortly. These never mean "not connected". */
export function isTemporaryServerStatus(status?: number) {
  return status === 408 || status === 429 || (status !== undefined && status >= 500 && status < 600);
}

export type ConnectionFailure = "auth" | "busy" | "unavailable" | "unexpected";

/** Sorts a failed connection check (the desktop bridge's errorCode and the
 *  server's HTTP status) into what the screen should do about it. */
export function classifyConnectionFailure(value: {
  errorCode?: string;
  upstreamStatus?: number;
}): ConnectionFailure {
  if (value.errorCode === "authentication_required") return "auth";
  if (isTemporaryServerStatus(value.upstreamStatus)) return "busy";
  if (value.errorCode === "unexpected_response") return "unexpected";
  return "unavailable";
}

/** The status that makes the server "busy" while it is connected: a rate limit
 *  or time-out (429, 408) on any request. A 5xx from a request keeps its own
 *  handling: on one route it is a partial failure, and when nothing answers
 *  (a lost transport also reports 5xx) the reconnect loop takes over. */
export function temporaryStatusOf(statuses: Array<number | undefined>) {
  return statuses.find((status) => status === 429 || status === 408);
}

/** Wait before the next try while the server is busy: 5, 10, 20, then 30 s. */
export function busyRetryDelay(attempt: number) {
  return Math.min(5000 * 2 ** Math.max(0, attempt), 30000);
}

/** Whole seconds until the next try, never below 0. */
export function busySecondsLeft(retryAt: number, now: number) {
  return Math.max(0, Math.ceil((retryAt - now) / 1000));
}

/** The one line shown while the server is busy: what happened, and when the
 *  next try is. Seconds are written as "s" so no plural form is needed. */
export function serverBusyText(
  status: number,
  secondsLeft: number,
  t: (english: string, japanese: string) => string,
) {
  const what = status === 429
    ? t(`The server is limiting requests (${status}).`, `サーバーが要求を制限しています（${status}）。`)
    : status === 408
      ? t(`The server did not answer in time (${status}).`, `サーバーの応答が時間内に返りませんでした（${status}）。`)
      : t(`The server is busy (${status}).`, `サーバーが混み合っています（${status}）。`);
  const when = secondsLeft > 0
    ? t(`Retrying in ${secondsLeft} s.`, `${secondsLeft} 秒後にもう一度試します。`)
    : t("Retrying now.", "もう一度試しています。");
  return t(`${what} ${when}`, `${what}${when}`);
}

export function isShellDeliveryUnknown(status?: number) {
  return status === undefined || status === 0 || status === 408 || status >= 500;
}

export function isXtermFocusReport(text: string) {
  return text === "\u001b[I" || text === "\u001b[O";
}

export function boundedQueue<T>(limit: number) {
  const values: T[] = [];
  return {
    get size() {
      return values.length;
    },
    push(value: T) {
      if (values.length >= limit) return false;
      values.push(value);
      return true;
    },
    shiftFor(matches: (value: T) => boolean) {
      const index = values.findIndex(matches);
      return index < 0 ? undefined : values.splice(index, 1)[0];
    },
    has(matches: (value: T) => boolean) {
      return values.some(matches);
    },
    discardWhere(discard: (value: T) => boolean) {
      let removed = 0;
      for (let index = values.length - 1; index >= 0; index--)
        if (discard(values[index])) {
          values.splice(index, 1);
          removed++;
        }
      return removed;
    },
  };
}

type UnknownDelivery = { queuedDiscarded: boolean; serverState?: string };
type PersistedDelivery = { identity: string; operationIDs: string[]; queuedDiscarded: boolean };
const shellDeliveryStorageKey = "createcode.shell-delivery.v1";
const unknownDeliveries = new Map<string, UnknownDelivery>();
const persistedDeliveries = new Map<string, PersistedDelivery>();
const deliveryListeners = new Set<() => void>();
let deliveryStorageFailed = false;

function writePersistedDeliveries() {
  if (typeof window === "undefined") return true;
  try {
    if (persistedDeliveries.size) {
      const serialized = JSON.stringify([...persistedDeliveries.values()]);
      if (persistedDeliveries.size > 128 || serialized.length > 512 * 1024) throw new Error("delivery safety state is full");
      window.localStorage.setItem(shellDeliveryStorageKey, serialized);
    } else {
      window.localStorage.removeItem(shellDeliveryStorageKey);
    }
    return true;
  } catch {
    deliveryStorageFailed = true;
    return false;
  }
}

export function restoreUnknownDeliveries() {
  if (typeof window === "undefined") return;
  try {
    const raw = window.localStorage.getItem(shellDeliveryStorageKey);
    if (!raw) return;
    const records: unknown = JSON.parse(raw);
    if (!Array.isArray(records) || records.length > 128) throw new Error("invalid delivery state");
    const validated: PersistedDelivery[] = [];
    for (const value of records) {
      if (!value || typeof value !== "object") throw new Error("invalid delivery record");
      const record = value as Partial<PersistedDelivery>;
      if (typeof record.identity !== "string" || record.identity.length > 4096 || !Array.isArray(record.operationIDs) || record.operationIDs.length > 128 || !record.operationIDs.every((id) => typeof id === "string" && /^[0-9a-f-]{36}$/i.test(id)) || typeof record.queuedDiscarded !== "boolean") throw new Error("invalid delivery record");
      validated.push({ identity: record.identity, operationIDs: record.operationIDs, queuedDiscarded: record.queuedDiscarded });
    }
    for (const restored of validated) {
      persistedDeliveries.set(restored.identity, restored);
      unknownDeliveries.set(restored.identity, { queuedDiscarded: restored.queuedDiscarded });
    }
    deliveryListeners.forEach((listener) => listener());
  } catch {
    deliveryStorageFailed = true;
  }
}

if (typeof window !== "undefined") restoreUnknownDeliveries();

export function unknownDeliveryLedger() {
  return {
    has: (key: string) => unknownDeliveries.has(key),
    get: (key: string) => unknownDeliveries.get(key) || null,
    listFor: (identity: string) =>
      [...unknownDeliveries.entries()].filter(([key]) => {
        const parsed = JSON.parse(key) as unknown[];
        return parsed[0] === identity;
      }),
    subscribe: (listener: () => void) => {
      deliveryListeners.add(listener);
      return () => deliveryListeners.delete(listener);
    },
    mark: (key: string, queuedDiscarded = false) => {
      const previous = unknownDeliveries.get(key);
      unknownDeliveries.set(key, {
        queuedDiscarded: queuedDiscarded || !!previous?.queuedDiscarded,
      });
      const record = persistedDeliveries.get(key) || { identity: key, operationIDs: [], queuedDiscarded: false };
      record.queuedDiscarded ||= queuedDiscarded;
      persistedDeliveries.set(key, record);
      writePersistedDeliveries();
      deliveryListeners.forEach((listener) => listener());
    },
    acknowledge: (key: string) => {
      const previous = unknownDeliveries.get(key);
      const previousPersisted = persistedDeliveries.get(key);
      const removed = unknownDeliveries.delete(key);
      if (!removed) return false;
      persistedDeliveries.delete(key);
      if (!writePersistedDeliveries()) {
        if (previous) unknownDeliveries.set(key, previous);
        if (previousPersisted) persistedDeliveries.set(key, previousPersisted);
        unknownDeliveries.set(key, { queuedDiscarded: previous?.queuedDiscarded ?? false, serverState: "local safeguard could not be cleared" });
        deliveryListeners.forEach((listener) => listener());
        return false;
      }
      deliveryListeners.forEach((listener) => listener());
      return true;
    },
    prepare: (identity: string, operationID: string) => {
      if (deliveryStorageFailed) return false;
      const record = persistedDeliveries.get(identity) || { identity, operationIDs: [], queuedDiscarded: false };
      if (!record.operationIDs.includes(operationID)) record.operationIDs.push(operationID);
      persistedDeliveries.set(identity, record);
      if (writePersistedDeliveries()) return true;
      record.operationIDs = record.operationIDs.filter((id) => id !== operationID);
      if (!record.operationIDs.length && !record.queuedDiscarded) persistedDeliveries.delete(identity);
      return false;
    },
    complete: (identity: string, operationID: string) => {
      const record = persistedDeliveries.get(identity);
      if (!record) return !deliveryStorageFailed;
      record.operationIDs = record.operationIDs.filter((id) => id !== operationID);
      if (!record.operationIDs.length && !record.queuedDiscarded && !unknownDeliveries.has(identity)) persistedDeliveries.delete(identity);
      return writePersistedDeliveries();
    },
    operationIDs: (identity: string) => [...(persistedDeliveries.get(identity)?.operationIDs || [])],
    setServerState: (identity: string, serverState: string) => {
      const previous = unknownDeliveries.get(identity);
      if (!previous) return;
      unknownDeliveries.set(identity, { ...previous, serverState });
      deliveryListeners.forEach((listener) => listener());
    },
  };
}
