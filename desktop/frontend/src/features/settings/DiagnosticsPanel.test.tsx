import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { DiagnosticsPanel } from "./DiagnosticsPanel.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, IS_REACT_ACT_ENVIRONMENT: true });

function response(body: unknown) {
  return new Response(JSON.stringify({ status: 200, body: JSON.stringify(body), headers: {} }), { status: 200 });
}

test("shows a live SSE request while connected and replaces it when closed", async () => {
  const originalFetch = globalThis.fetch;
  let reads = 0;
  globalThis.fetch = async (input) => {
    if (String(input) === "/desktop-api/diagnostics") {
      return new Response(JSON.stringify({ enabled: true, entries: [] }), { status: 200 });
    }
    assert.equal(String(input), "/desktop-api/request");
    reads++;
    const inProgress = reads === 1;
    return response({
      enabled: true,
      entries: [{ at: "2026-10-28T00:00:00Z", kind: "api", requestId: "sse-1", method: "GET", path: "/api/v1/events", status: 200, durationMs: 20, requestBytes: 0, responseBytes: inProgress ? 48 : 96, responseBody: "event: connected\\ndata: ready", inProgress }],
    });
  };
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => { root.render(createElement(DiagnosticsPanel)); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.match(container.textContent || "", /GET \/api\/v1\/events.*streaming/);
    assert.match(container.textContent || "", /48 B/);
    const refresh = [...container.querySelectorAll("button")].find((button) => button.textContent === "Refresh")!;
    await act(async () => { refresh.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.doesNotMatch(container.textContent || "", /streaming/);
    assert.match(container.textContent || "", /96 B/);
    assert.equal(reads, 2);
  } finally {
    globalThis.fetch = originalFetch;
    await act(async () => root.unmount());
    container.remove();
  }
});

test("shows desktop connection diagnostics while server diagnostics are unavailable", async () => {
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async (input) => {
    if (String(input) === "/desktop-api/diagnostics") {
      return new Response(JSON.stringify({ enabled: true, entries: [{ at: "2026-10-28T00:00:00Z", kind: "api", source: "desktop", method: "GET", path: "/api/v1/version", status: 401, durationMs: 12, requestBytes: 0, responseBytes: 0, message: "authentication_required" }] }), { status: 200 });
    }
    assert.equal(String(input), "/desktop-api/request");
    return new Response(JSON.stringify({ status: 502, body: "server unavailable", headers: {} }), { status: 200 });
  };
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => { root.render(createElement(DiagnosticsPanel)); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.match(container.textContent || "", /Server capture unavailable/);
    assert.match(container.textContent || "", /Desktop · GET \/api\/v1\/version · 401/);
    assert.match(container.textContent || "", /without request bodies/);
  } finally {
    globalThis.fetch = originalFetch;
    await act(async () => root.unmount());
    container.remove();
  }
});

test("combines desktop and server records through enable, outage, reconnect, export, and disable", async () => {
  const originalFetch = globalThis.fetch;
  const originalCreateObjectURL = URL.createObjectURL;
  const originalRevokeObjectURL = URL.revokeObjectURL;
  const originalAnchorClick = dom.window.HTMLAnchorElement.prototype.click;
  let localEnabled = false;
  let serverEnabled = false;
  let serverAvailable = true;
  let localEntries: Array<Record<string, unknown>> = [];
  let serverEntries: Array<Record<string, unknown>> = [];
  const mutations: string[] = [];
  let downloadBlob: Blob | undefined;
  let downloadName = "";

  globalThis.fetch = async (input, init) => {
    const url = String(input);
    const method = init?.method || "GET";
    if (url === "/desktop-api/diagnostics") {
      if (method === "GET") return new Response(JSON.stringify({ enabled: localEnabled, entries: localEntries }), { status: 200 });
      assert.equal(method, "PUT");
      const next = JSON.parse(String(init?.body || "{}")) as { enabled: boolean };
      mutations.push(`desktop:${next.enabled}`);
      if (next.enabled && !localEnabled) localEntries = [];
      localEnabled = next.enabled;
      return new Response(JSON.stringify({ enabled: localEnabled, entries: localEntries }), { status: 200 });
    }

    assert.equal(url, "/desktop-api/request");
    const request = JSON.parse(String(init?.body || "{}")) as { method: string; path: string; body?: string };
    assert.equal(request.path, "/api/v1/diagnostics/requests");
    if (!serverAvailable) {
      if (localEnabled && request.method === "GET") {
        localEntries.push({ at: "2026-10-28T00:00:00.500Z", kind: "api", source: "desktop", method: "GET", path: request.path, status: 503, durationMs: 9, requestBytes: 0, responseBytes: 0, message: "server_unavailable" });
      }
      return new Response(JSON.stringify({ status: 503, body: "server unavailable", headers: {} }), { status: 200 });
    }

    if (request.method === "PUT") {
      const next = JSON.parse(request.body || "{}") as { enabled: boolean };
      mutations.push(`server:${next.enabled}`);
      if (next.enabled && !serverEnabled) serverEntries = [];
      serverEnabled = next.enabled;
    }
    return response({ enabled: serverEnabled, entries: serverEntries });
  };
  URL.createObjectURL = (blob) => { downloadBlob = blob as Blob; return "blob:diagnostics-test"; };
  URL.revokeObjectURL = () => {};
  dom.window.HTMLAnchorElement.prototype.click = function () { downloadName = this.download; };

  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  const button = (label: string) => [...container.querySelectorAll("button")].find((item) => item.textContent === label)!;
  try {
    await act(async () => { root.render(createElement(DiagnosticsPanel)); await new Promise((resolve) => setTimeout(resolve, 0)); });
    await act(async () => { button("Turn diagnostics on").click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.deepEqual(mutations, ["desktop:true", "server:true"]);
    assert.match(container.textContent || "", /Desktop recording on.*Server recording on/);

    serverAvailable = false;
    await act(async () => { button("Refresh").click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.match(container.textContent || "", /Server capture unavailable/);
    assert.match(container.textContent || "", /Desktop · GET \/api\/v1\/diagnostics\/requests · 503/);

    serverEntries = [
      { at: "2026-10-28T00:00:01.000Z", kind: "api", requestId: "api-1", method: "GET", path: "/api/v1/status", status: 500, durationMs: 23, requestBytes: 0, responseBytes: 46, responseBody: "{\"detail\":\"fixture failure\"}" },
      { at: "2026-10-28T00:00:02.000Z", kind: "server", message: "api fault status=500 requestId=api-1 token=[REDACTED]" },
    ];
    serverAvailable = true;
    await act(async () => { button("Refresh").click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.match(container.textContent || "", /Server recording on/);
    assert.match(container.textContent || "", /Server · GET \/api\/v1\/status · 500/);
    assert.match(container.textContent || "", /api fault status=500 requestId=api-1 token=\[REDACTED\]/);

    await act(async () => { button("Download log").click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.equal(downloadName, "createcode-diagnostics.json");
    assert.ok(downloadBlob);
    const exported = await downloadBlob!.text();
    assert.match(exported, /"source": "desktop"/);
    assert.match(exported, /"path": "\/api\/v1\/status"/);
    assert.match(exported, /api fault status=500 requestId=api-1 token=\[REDACTED\]/);
    assert.doesNotMatch(exported, /server unavailable/);

    await act(async () => { button("Turn diagnostics off").click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.deepEqual(mutations, ["desktop:true", "server:true", "desktop:false", "server:false"]);
    assert.match(container.textContent || "", /Desktop recording off.*Server recording off/);
  } finally {
    globalThis.fetch = originalFetch;
    URL.createObjectURL = originalCreateObjectURL;
    URL.revokeObjectURL = originalRevokeObjectURL;
    dom.window.HTMLAnchorElement.prototype.click = originalAnchorClick;
    await act(async () => root.unmount());
    container.remove();
  }
});

test("treats an empty null diagnostics buffer as an empty list", async () => {
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async (input) => {
    if (String(input) === "/desktop-api/diagnostics") {
      return new Response(JSON.stringify({ enabled: false, entries: null }), { status: 200 });
    }
    assert.equal(String(input), "/desktop-api/request");
    return response({ status: 502, body: "server unavailable", headers: {} });
  };
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => { root.render(createElement(DiagnosticsPanel)); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.match(container.textContent || "", /0 \/ 1000/);
    assert.doesNotMatch(container.textContent || "", /entries is not iterable/);
    const start = [...container.querySelectorAll("button")].find((button) => button.textContent === "Turn diagnostics on")!;
    assert.equal(start.disabled, false);
  } finally {
    globalThis.fetch = originalFetch;
    await act(async () => root.unmount());
    container.remove();
  }
});
