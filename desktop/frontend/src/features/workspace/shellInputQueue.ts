import { useI18n } from "../../i18n";
import { APIError, json } from "../../api";
import { createElement, useSyncExternalStore } from "react";
import { isShellDeliveryUnknown, unknownDeliveryLedger } from "./safety";

export type ShellInput = { text: string; key: string; queuedAt: number };
export type ShellInputSnapshot = {
  queued: number;
  sending: boolean;
  discarded: number;
  error: string;
};

export class ShellInputQueue {
  private queue: ShellInput[] = [];
  private sending = false;
  private discarded = 0;
  private error = "";
  private listeners = new Set<() => void>();
  private touchedAt = Date.now();
  private current: ShellInputSnapshot = {
    queued: 0,
    sending: false,
    discarded: 0,
    error: "",
  };

  constructor(
    private readonly identity: string,
    private readonly sendRequest: (item: ShellInput) => Promise<unknown>,
    private readonly now: () => number = Date.now,
  ) {}

  snapshot = () => this.current;

  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  };

  enqueue(text: string) {
    if (
      !text ||
      unknownDeliveryLedger().has(this.identity) ||
      this.queue.length >= 128
    ) return false;
    this.queue.push({ text, key: crypto.randomUUID(), queuedAt: this.now() });
    this.error = "";
    this.publish();
    void this.drain();
    return true;
  }

  connectionChanging() {
    if (!this.sending && !this.queue.length) return;
    const queuedDiscarded = this.queue.length > Number(this.sending);
    this.discarded += this.queue.length;
    this.queue = [];
    unknownDeliveryLedger().mark(this.identity, queuedDiscarded);
    this.error = "";
    this.publish();
  }

  canExpire(now: number) {
    return !this.sending && !this.queue.length && now - this.touchedAt >= 30 * 60_000;
  }

  private async drain() {
    if (this.sending || unknownDeliveryLedger().has(this.identity)) return;
    this.sending = true;
    this.publish();
    try {
      while (this.queue.length && !unknownDeliveryLedger().has(this.identity)) {
        const item = this.queue[0];
        if (this.now() - item.queuedAt > 5 * 60_000) {
          this.queue.shift();
          this.discarded++;
          this.error = "Unsent Shell input was discarded after waiting more than 5 minutes.";
          this.publish();
          continue;
        }
        if (!unknownDeliveryLedger().prepare(this.identity, item.key)) {
          this.queue.shift();
          this.discarded++;
          this.error = "Shell input was not sent because its safety record could not be saved on this device.";
          this.publish();
          break;
        }
        try {
          await this.sendRequest(item);
          if (!unknownDeliveryLedger().complete(this.identity, item.key)) {
            this.queue.shift();
            this.discarded += this.queue.length;
            this.queue = [];
            unknownDeliveryLedger().mark(this.identity, true);
            break;
          }
          if (this.queue[0] === item) this.queue.shift();
        } catch (error) {
          this.queue.shift();
          const discarded = this.queue.length;
          this.discarded += discarded;
          this.queue = [];
          const status = error instanceof APIError ? error.status : undefined;
          if (isShellDeliveryUnknown(status)) {
            unknownDeliveryLedger().mark(this.identity, discarded > 0);
            this.error = "";
          } else {
            unknownDeliveryLedger().complete(this.identity, item.key);
            this.error = `Shell input was rejected; ${this.discarded} queued input item(s) were discarded.`;
          }
          break;
        }
      }
    } finally {
      this.sending = false;
      this.publish();
    }
  }

  private publish() {
    this.touchedAt = this.now();
    this.current = {
      queued: Math.max(0, this.queue.length - Number(this.sending)),
      sending: this.sending,
      discarded: this.discarded,
      error: this.error,
    };
    this.listeners.forEach((listener) => listener());
  }
}

const queues = new Map<string, ShellInputQueue>();
const reconcilingDeliveries = new Set<string>();
const reconciledDeliveries = new Set<string>();

export function shellInputQueue(identity: string, terminal: string) {
  const now = Date.now();
  for (const [key, value] of queues) if (value.canExpire(now)) queues.delete(key);
  let queue = queues.get(identity);
  if (!queue) {
    queue = new ShellInputQueue(identity, (item) =>
      json(
        `/terminals/${encodeURIComponent(terminal)}/input`,
        "POST",
        { text: item.text },
        { "Idempotency-Key": item.key },
      ),
    );
    queues.set(identity, queue);
  }
  if (terminal && !reconcilingDeliveries.has(identity)) {
    const operationIDs = unknownDeliveryLedger().operationIDs(identity).filter((operationID) => !reconciledDeliveries.has(`${identity}\0${operationID}`));
    if (operationIDs.length) {
      reconcilingDeliveries.add(identity);
      operationIDs.forEach((operationID) => reconciledDeliveries.add(`${identity}\0${operationID}`));
      void Promise.all(operationIDs.map(async (operationID) => {
        const result = await json<{ state: string; httpStatus?: number }>(
          `/terminals/${encodeURIComponent(terminal)}/input-status/${encodeURIComponent(operationID)}`,
        );
        return result.state === "response-stored" ? `${result.state} (${result.httpStatus})` : result.state;
      })).then((states) => {
        unknownDeliveryLedger().setServerState(identity, [...new Set(states)].join(", "));
      }).catch(() => {
        unknownDeliveryLedger().setServerState(identity, "status could not be checked; output review is still required");
      }).finally(() => reconcilingDeliveries.delete(identity));
    }
  }
  return queue;
}

export function shellInputConnectionChanging() {
  queues.forEach((queue) => queue.connectionChanging());
}

export function useShellInputQueue(queue: ShellInputQueue) {
  return useSyncExternalStore(queue.subscribe, queue.snapshot, queue.snapshot);
}

export function ShellInputQueueStatus({ queue }: { queue: ShellInputQueue }) {
  const { t } = useI18n();
  const state = useShellInputQueue(queue);
  if (!state.sending && !state.queued && !state.error) return null;
  return createElement(
    "p",
    { className: "subtle", role: "status" },
    state.error ||
      t(`Shell input ${state.sending ? "sending" : "queued"}${state.queued ? ` · ${state.queued} waiting` : ""}.`, `シェル入力を${state.sending ? "送信中" : "待機中"}${state.queued ? ` · ${state.queued}件待機` : ""}。`),
  );
}
