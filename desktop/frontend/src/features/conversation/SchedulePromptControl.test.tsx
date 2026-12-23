import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import SchedulePromptControl from "./SchedulePromptControl.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, IS_REACT_ACT_ENVIRONMENT: true });

function bridgeResponse(status: number, body: unknown) {
  return new Response(JSON.stringify({ status, body: JSON.stringify(body), headers: {} }), { status: 200 });
}

function props(element: Element) {
  const key = Object.keys(element).find((name) => name.startsWith("__reactProps$"));
  return key ? (element as unknown as Record<string, Record<string, (event: unknown) => void>>)[key] : {};
}

test("scheduling with composer attachments requires explicit text-only acknowledgement", async () => {
  const originalFetch = globalThis.fetch;
  const calls: Array<{ method: string; path: string; body?: Record<string, unknown> }> = [];
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { method: string; path: string; body?: string };
    const body = request.body ? JSON.parse(request.body) as Record<string, unknown> : undefined;
    calls.push({ method: request.method, path: request.path, body });
    if (request.path === "/api/v1/schedules?status=active") return bridgeResponse(200, { items: [] });
    if (request.path === "/api/v1/schedules" && request.method === "POST") return bridgeResponse(201, { id: "sch_synthetic" });
    throw new Error(`Unexpected request: ${request.method} ${request.path}`);
  };

  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => { root.render(createElement(SchedulePromptControl, { sessionID: "ses_synthetic", cwd: "C:/synthetic", prompt: "Review the attached image.", mode: "ask", model: "provider/model-synthetic", agentName: "reviewer", hasAttachments: true, attachmentFingerprint: "first-file" })); });
    await act(async () => { container.querySelector<HTMLButtonElement>('[aria-label="Schedule this prompt"]')!.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });

    const schedule = [...container.querySelectorAll("button")].find((button) => button.textContent === "Schedule once")!;
    assert.equal(schedule.disabled, true);
    assert.match(container.textContent || "", /Scheduled tasks store the prompt as text/);
    assert.equal(calls.some((call) => call.method === "POST"), false);

    const acknowledgement = container.querySelector<HTMLInputElement>('input[type="checkbox"]')!;
    await act(async () => { acknowledgement.click(); });
    assert.equal(schedule.disabled, false);
    await act(async () => {
      root.render(createElement(SchedulePromptControl, { sessionID: "ses_synthetic", cwd: "C:/synthetic", prompt: "Review the attached image.", mode: "ask", model: "provider/model-synthetic", agentName: "reviewer", hasAttachments: true, attachmentFingerprint: "another-file" }));
    });
    assert.equal(container.querySelector<HTMLInputElement>('input[type="checkbox"]')?.checked, false);
    assert.equal([...container.querySelectorAll("button")].find((button) => button.textContent === "Schedule once")?.disabled, true);
    await act(async () => { container.querySelector<HTMLInputElement>('input[type="checkbox"]')!.click(); });
    await act(async () => { schedule.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });

    const post = calls.find((call) => call.method === "POST");
    assert.ok(post);
    assert.equal(post.body?.prompt, "Review the attached image.");
    assert.equal(post.body?.model, "provider/model-synthetic");
    assert.equal(post.body?.agentName, "reviewer");
    assert.equal(post.body?.timezone, Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC");
    assert.equal("attachments" in (post.body || {}), false);
  } finally {
    globalThis.fetch = originalFetch;
    await act(async () => root.unmount());
    container.remove();
  }
});

test("one-time scheduling shows the inferred local timezone without asking the user to choose it", async () => {
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { method: string; path: string };
    assert.equal(request.method, "GET");
    assert.equal(request.path, "/api/v1/schedules?status=active");
    return bridgeResponse(200, { items: [] });
  };

  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => { root.render(createElement(SchedulePromptControl, { sessionID: "ses_local_time", cwd: "C:/synthetic", prompt: "Run the report.", mode: "build", model: "deepseek-flash" })); });
    await act(async () => { container.querySelector<HTMLButtonElement>('[aria-label="Schedule this prompt"]')!.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });

    const timezone = Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";
    assert.match(container.textContent || "", new RegExp(`Time is entered in your local timezone \\(${timezone}\\)`));
    assert.equal(container.querySelectorAll('select[aria-label*="Timezone"], input[aria-label*="Timezone"]').length, 0);
    assert.equal([...container.querySelectorAll("button")].find((button) => button.textContent === "Schedule once")?.disabled, false);
  } finally {
    globalThis.fetch = originalFetch;
    await act(async () => root.unmount());
    container.remove();
  }
});

test("reopening a long-lived scheduler moves an expired date-based stop default after its refreshed first run", async () => {
  const originalFetch = globalThis.fetch;
  const originalNow = Date.now;
  let now = Date.parse("2026-01-01T10:00:00Z");
  Date.now = () => now;
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { method: string; path: string };
    assert.equal(request.method, "GET");
    assert.equal(request.path, "/api/v1/schedules?status=active");
    return bridgeResponse(200, { items: [] });
  };

  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => { root.render(createElement(SchedulePromptControl, { sessionID: "ses_reopened", cwd: "C:/synthetic", prompt: "Run the report.", mode: "build", model: "deepseek-flash" })); });
    const trigger = container.querySelector<HTMLButtonElement>('[aria-label="Schedule this prompt"]')!;
    await act(async () => { trigger.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    const recurrence = container.querySelector<HTMLSelectElement>(".schedule-prompt-repeat select")!;
    await act(async () => props(recurrence).onChange({ target: { value: "daily" } }));
    const stopAfter = container.querySelectorAll<HTMLInputElement>('.schedule-prompt-repeat input[type="number"]')[1];
    await act(async () => props(stopAfter).onChange({ target: { value: "0" } }));
    assert.equal(stopAfter.value, "0");
    assert.equal(container.querySelectorAll('input[type="datetime-local"]').length, 2);
    const close = container.querySelector<HTMLButtonElement>('[aria-label="Close"]')!;
    await act(async () => { close.click(); });

    now += 60 * 86400000;
    await act(async () => { trigger.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    const dateInputs = container.querySelectorAll<HTMLInputElement>('input[type="datetime-local"]');
    assert.equal(dateInputs.length, 2);
    assert.ok(Date.parse(dateInputs[1].value) > Date.parse(dateInputs[0].value), "stop date must remain after the refreshed first run");
  } finally {
    Date.now = originalNow;
    globalThis.fetch = originalFetch;
    await act(async () => root.unmount());
    container.remove();
  }
});

test("scheduler shows uncertain outcomes and never offers cancellation for a running task", async () => {
  const originalFetch = globalThis.fetch;
  const calls: Array<{ method: string; path: string }> = [];
  let dismissed = false;
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { method: string; path: string };
    calls.push(request);
    if (request.path === "/api/v1/schedules?status=active") {
      return bridgeResponse(200, { items: [
        { ID: "sch_pending", SessionID: "ses_recovery", Prompt: "future", RunAt: Date.now() + 60_000, Status: "pending", Mode: "plan", Recurrence: "weekly", Every: 2, Occurrence: 1, StopAfter: 5, Timezone: "Asia/Tokyo" },
        { ID: "sch_running", SessionID: "ses_recovery", Prompt: "active", RunAt: Date.now() - 10_000, Status: "running", Mode: "build" },
        ...(!dismissed ? [{ ID: "sch_unknown", SessionID: "ses_recovery", Prompt: "possibly already ran", RunAt: Date.now() - 20_000, Status: "interrupted_unknown", Mode: "plan" }] : []),
        { ID: "sch_other", SessionID: "ses_other", Prompt: "private to other thread", RunAt: Date.now(), Status: "interrupted_unknown", Mode: "plan" },
      ] });
    }
    if (request.path === "/api/v1/schedules/sch_unknown/cancel" && request.method === "POST") {
      dismissed = true;
      return bridgeResponse(200, { status: "cancelled" });
    }
    throw new Error(`Unexpected request: ${request.method} ${request.path}`);
  };

  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => { root.render(createElement(SchedulePromptControl, { sessionID: "ses_recovery", cwd: "C:/synthetic", prompt: "Draft", mode: "plan" })); });
    await act(async () => { container.querySelector<HTMLButtonElement>('[aria-label="Schedule this prompt"]')!.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.match(container.textContent || "", /The execution lease expired before the result was saved/);
    assert.match(container.textContent || "", /This task is running and cannot be cancelled here/);
    assert.doesNotMatch(container.textContent || "", /private to other thread/);
    assert.match(container.textContent || "", /Scheduled · Every 2 weeks · 1 of 5 · Asia\/Tokyo/);
    assert.match(container.textContent || "", /Outcome unknown/);
    assert.equal([...container.querySelectorAll("button")].filter((button) => button.textContent === "Dismiss").length, 1);
    const active = container.querySelector(".schedule-prompt-item:nth-of-type(2)");
    assert.equal(active?.querySelector("button"), null, "a running task must not expose a cancel action");

    const dismiss = [...container.querySelectorAll("button")].find((button) => button.textContent === "Dismiss")!;
    await act(async () => { dismiss.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.equal(calls.filter((call) => call.method === "POST").length, 1);
    assert.doesNotMatch(container.textContent || "", /The execution lease expired before the result was saved/);
  } finally {
    globalThis.fetch = originalFetch;
    await act(async () => root.unmount());
    container.remove();
  }
});

test("a refused schedule says so, also after the list was read again", async () => {
  const originalFetch = globalThis.fetch;
  const methods: string[] = [];
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { method: string };
    methods.push(request.method);
    return request.method === "POST" ? bridgeResponse(400, { title: "invalid schedule", detail: "the folder is gone" }) : bridgeResponse(200, { items: [] });
  };
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  const press = (button: HTMLButtonElement) => act(async () => { button.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
  try {
    await act(async () => { root.render(createElement(SchedulePromptControl, { sessionID: "ses_refused", cwd: "C:/synthetic", prompt: "Run the report.", mode: "build" })); });
    await press(container.querySelector<HTMLButtonElement>('[aria-label="Schedule this prompt"]')!);
    await press([...container.querySelectorAll("button")].find((button) => button.textContent === "Schedule once")!);
    assert.deepEqual(methods, ["GET", "POST", "GET"]);
    assert.match(container.querySelector('.schedule-prompt-error')?.textContent || "", /was not scheduled.*the folder is gone/);
  } finally {
    globalThis.fetch = originalFetch;
    await act(async () => root.unmount());
    container.remove();
  }
});
