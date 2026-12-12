import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import { JSDOM } from "jsdom";
import {
  boundedQueue,
  busyRetryDelay,
  busySecondsLeft,
  canManualSave,
  canAutoSave,
  classifyApiStatus,
  classifyConnectionFailure,
  classifySaveFailure,
  draftKey,
  isShellDeliveryUnknown,
  isTemporaryServerStatus,
  isXtermFocusReport,
  nextSaveFailure,
  serverBusyText,
  temporaryStatusOf,
  unknownDeliveryLedger,
} from "./safety.ts";

test("a busy server (408, 429, 5xx) is kept apart from a lost or refused connection", () => {
  for (const status of [408, 429, 500, 503]) assert.equal(isTemporaryServerStatus(status), true, String(status));
  for (const status of [undefined, 0, 200, 400, 401, 404, 409, 600]) assert.equal(isTemporaryServerStatus(status), false, String(status));
  assert.equal(classifyConnectionFailure({ errorCode: "unexpected_response", upstreamStatus: 429 }), "busy");
  assert.equal(classifyConnectionFailure({ errorCode: "unexpected_response", upstreamStatus: 503 }), "busy");
  assert.equal(classifyConnectionFailure({ errorCode: "unexpected_response", upstreamStatus: 404 }), "unexpected");
  assert.equal(classifyConnectionFailure({ errorCode: "authentication_required", upstreamStatus: 401 }), "auth");
  assert.equal(classifyConnectionFailure({ errorCode: "server_unavailable" }), "unavailable");
  assert.equal(temporaryStatusOf([undefined, 404, 429, 503]), 429);
  assert.equal(temporaryStatusOf([401, 404]), undefined);
  assert.equal(temporaryStatusOf([503]), undefined, "a 5xx from a request is a partial failure or a lost transport, not a rate limit");
  assert.equal(temporaryStatusOf([503, 408]), 408);
  assert.deepEqual([0, 1, 2, 3, 9].map(busyRetryDelay), [5000, 10000, 20000, 30000, 30000]);
});

test("the busy line says what happened and counts down to the next try", () => {
  const en = (english: string) => english;
  const ja = (_english: string, japanese: string) => japanese;
  assert.equal(busySecondsLeft(10_000, 4_001), 6);
  assert.equal(busySecondsLeft(10_000, 12_000), 0);
  assert.equal(serverBusyText(429, 5, en), "The server is limiting requests (429). Retrying in 5 s.");
  assert.equal(serverBusyText(429, 5, ja), "サーバーが要求を制限しています（429）。5 秒後にもう一度試します。");
  assert.equal(serverBusyText(503, 1, en), "The server is busy (503). Retrying in 1 s.");
  assert.equal(serverBusyText(408, 0, en), "The server did not answer in time (408). Retrying now.");
  assert.doesNotMatch(serverBusyText(429, 3, en), /too many requests/i);
});

test("drafts are isolated by server and session", () => {
  assert.notEqual(draftKey("https://a.test", "same"), draftKey("https://b.test", "same"));
  assert.notEqual(draftKey("https://a.test", "one"), draftKey("https://a.test", "two"));
});

test("xterm focus reports are not treated as Shell keystrokes", () => {
  assert.equal(isXtermFocusReport("\u001b[I"), true);
  assert.equal(isXtermFocusReport("\u001b[O"), true);
  assert.equal(isXtermFocusReport("echo marker\r"), false);
  assert.equal(isXtermFocusReport("\u001b"), false);
});

test("queued shell input stays with its terminal and has a hard bound", () => {
  const queue = boundedQueue<{ identity: string; terminal: string; text: string }>(2);
  assert.equal(queue.push({ identity: "a", terminal: "t1", text: "one" }), true);
  assert.equal(queue.push({ identity: "a", terminal: "t1", text: "two" }), true);
  assert.equal(queue.push({ identity: "b", terminal: "t2", text: "three" }), false);
  assert.deepEqual(queue.shiftFor((item) => item.identity === "b"), undefined);
  assert.deepEqual(queue.shiftFor((item) => item.identity === "a"), { identity: "a", terminal: "t1", text: "one" });
  queue.discardWhere((item) => item.identity !== "b");
  assert.equal(queue.size, 0);
});

test("unknown shell delivery survives panel remount and remains terminal scoped", () => {
  const firstMount = unknownDeliveryLedger();
  firstMount.mark("[\"server\",\"cwd\",\"session\",\"terminal-a\"]");
  const remountedPanel = unknownDeliveryLedger();
  assert.equal(remountedPanel.has("[\"server\",\"cwd\",\"session\",\"terminal-a\"]"), true);
  assert.equal(remountedPanel.has("[\"server\",\"cwd\",\"session\",\"terminal-b\"]"), false);
  remountedPanel.acknowledge("[\"server\",\"cwd\",\"session\",\"terminal-a\"]");
  assert.equal(firstMount.has("[\"server\",\"cwd\",\"session\",\"terminal-a\"]"), false);
});

test("shell delivery treats timeout and server failures as ambiguous", () => {
  assert.equal(isShellDeliveryUnknown(undefined), true);
  assert.equal(isShellDeliveryUnknown(0), true);
  assert.equal(isShellDeliveryUnknown(408), true);
  assert.equal(isShellDeliveryUnknown(500), true);
  assert.equal(isShellDeliveryUnknown(400), false);
  assert.equal(isShellDeliveryUnknown(401), false);
});

test("save failures retry based on typed state, not the displayed error text", () => {
  assert.equal(classifySaveFailure(503), "retryable-error");
  assert.equal(classifySaveFailure(0), "retryable-error");
  assert.equal(classifySaveFailure(408), "retryable-error");
  assert.equal(classifySaveFailure(429), "retryable-error");
  assert.equal(classifySaveFailure(401), "auth-error");
  assert.equal(classifySaveFailure(403), "auth-error");
  assert.equal(classifySaveFailure(404), "missing");
  assert.equal(classifySaveFailure(412), "conflict");
  assert.equal(classifySaveFailure(409), "conflict");
  assert.equal(classifySaveFailure(422), "rejected");
  assert.equal(canAutoSave("retryable-error", 0), true);
  assert.equal(canAutoSave("retryable-error", 3), false);
  assert.equal(canAutoSave("dirty", 3), true);
  assert.equal(canAutoSave("auth-error", 0), false);
  assert.equal(canAutoSave("conflict", 0), false);
  const changedErrorCopy = "Save failed. Your edits are retained. Network disconnected.";
  assert.match(changedErrorCopy, /^Save failed\./);
  assert.equal(canAutoSave("retryable-error", 0), true);
  assert.equal(canAutoSave("retryable-error", 3), false);
  assert.equal(canManualSave("retryable-error", true, false), true);
  assert.equal(canManualSave("missing", true, false), false);
  assert.equal(canManualSave("dirty", true, true), false);
  assert.deepEqual(nextSaveFailure("retryable-error", 2, true), {
    state: "dirty",
    retries: 0,
  });
  assert.deepEqual(nextSaveFailure("retryable-error", 2, false), {
    state: "retryable-error",
    retries: 3,
  });
  assert.deepEqual(nextSaveFailure("auth-error", 2, true), {
    state: "auth-error",
    retries: 0,
  });
});

test("API reachability errors stay separate from the SSE stream state", () => {
  assert.equal(classifyApiStatus([]), "online");
  assert.equal(classifyApiStatus([{ ok: true }, { ok: false, status: 401 }]), "auth-error");
  assert.equal(classifyApiStatus([{ ok: true }, { ok: false, status: 403 }]), "partial");
  assert.equal(classifyApiStatus([{ ok: false, status: 0 }, { ok: false }]), "offline");
  assert.equal(classifyApiStatus([{ ok: true }, { ok: false, status: 503 }]), "partial");
  assert.equal(classifyApiStatus([{ ok: false, status: 503 }]), "partial");
  assert.equal(classifyApiStatus([{ ok: false, status: 502, reachable: false }]), "offline");
  assert.equal(classifyApiStatus([{ ok: true }, { ok: false, status: 502, reachable: false }]), "partial");
});

test("the desktop does not use an unscoped in-memory-only chat draft key", () => {
  const source = readFileSync(new URL("../../App.tsx", import.meta.url), "utf8");
  assert.doesNotMatch(source, /drafts\[prefs\.active\]/);
});

test("Shell refuses input when local durable delivery storage fails", () => {
  const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
  Object.defineProperty(globalThis, "window", { configurable: true, value: dom.window });
  Object.defineProperty(dom.window, "localStorage", {
    configurable: true,
    value: { setItem() { throw new Error("quota exceeded"); }, removeItem() {} },
  });
  const identity = JSON.stringify(["server", "cwd", "session", "terminal-storage-failure"]);
  assert.equal(unknownDeliveryLedger().prepare(identity, "123e4567-e89b-12d3-a456-426614174000"), false);
  assert.deepEqual(unknownDeliveryLedger().operationIDs(identity), []);
  dom.window.close();
});
