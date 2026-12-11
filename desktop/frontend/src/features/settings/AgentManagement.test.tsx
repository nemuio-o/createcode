import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { AgentManagement } from "./AgentManagement.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, IS_REACT_ACT_ENVIRONMENT: true });

type Agent = { id: string; name: string; model: string; cwd: string; mode: string; system: string; created_at: number; updated_at: number };
type Sent = { method: string; path: string; body?: string; headers?: Record<string, string> };

function response(status: number, body: unknown = {}, headers: Record<string, string> = {}) {
  return new Response(JSON.stringify({ status, body: status === 204 ? "" : JSON.stringify(body), headers }), { status: 200 });
}

function props(element: Element) {
  const key = Object.keys(element).find((name) => name.startsWith("__reactProps$"));
  return key ? (element as unknown as Record<string, Record<string, (event: never) => void>>)[key] : {};
}

function setup() {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  return { container, root, cleanup: () => { act(() => root.unmount()); container.remove(); } };
}

async function change(container: HTMLElement, label: string, value: string) {
  const field = container.querySelector(`[aria-label="${label}"]`)! as HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement;
  assert.ok(field, `missing ${label}`);
  const key = Object.keys(field).find((name) => name.startsWith("__reactProps$"));
  const handler = key ? (field as unknown as Record<string, { onChange?: (event: { target: { value: string } }) => void }>)[key].onChange : undefined;
  assert.ok(handler, `missing React change handler for ${label}`);
  await act(async () => handler({ target: { value } }));
}

test("agent edits use the fetched ETag and retain text after a conflict without retrying", async () => {
  const originalFetch = globalThis.fetch;
  let agents: Agent[] = [{ id: "a1", name: "reviewer", model: "model-a", cwd: "C:/repo", mode: "plan", system: "Read carefully", created_at: 1, updated_at: 1 }];
  const sent: Sent[] = [];
  let staleNextUpdate = false;
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as Sent;
    sent.push(request);
    if (request.path === "/api/v1/agents" && request.method === "GET") return response(200, { items: agents });
    const name = request.path.split("/").at(-1) || "";
    if (request.path === `/api/v1/agents/${name}` && request.method === "GET") {
      const agent = agents.find((item) => item.name === decodeURIComponent(name));
      return agent ? response(200, agent, { ETag: `"agent-${agent.updated_at}"` }) : response(404, { detail: "missing" });
    }
    if (request.path === `/api/v1/agents/${name}` && request.method === "PUT") {
      if (staleNextUpdate) { staleNextUpdate = false; return response(412, { detail: "stale" }); }
      assert.equal(request.headers?.["If-Match"], `"agent-${agents[0].updated_at}"`);
      agents = [{ ...agents[0], ...(JSON.parse(request.body || "{}") as Partial<Agent>), updated_at: agents[0].updated_at + 1 }];
      return response(200, agents[0], { ETag: `"agent-${agents[0].updated_at}"` });
    }
    throw new Error(`Unexpected request: ${request.method} ${request.path}`);
  };
  const view = setup();
  try {
    await act(async () => { view.root.render(createElement(AgentManagement)); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.match(view.container.textContent || "", /reviewer/);
    await act(async () => { [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Edit")!.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.ok(view.container.querySelector('[aria-label="Edit reviewer"]'));
    await change(view.container, "Agent model", "model-b");
    await change(view.container, "Agent system instructions", "Updated instructions");
    await act(async () => { (view.container.querySelector('[aria-label="Edit reviewer"] button[type="submit"]') as HTMLButtonElement).click(); });
    assert.equal(agents[0].model, "model-b");
    assert.equal(agents[0].system, "Updated instructions");
    assert.equal(sent.filter((request) => request.method === "PUT").length, 1);
    assert.match(view.container.textContent || "", /Agent updated/);

    await act(async () => { [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Edit")!.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    await change(view.container, "Agent system instructions", "Keep this conflicting draft");
    staleNextUpdate = true;
    await act(async () => { (view.container.querySelector('[aria-label="Edit reviewer"] button[type="submit"]') as HTMLButtonElement).click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.equal((view.container.querySelector('[aria-label="Agent system instructions"]') as HTMLTextAreaElement).value, "Keep this conflicting draft");
    assert.match(view.container.textContent || "", /changed on the server/);
    assert.equal(sent.filter((request) => request.method === "PUT").length, 2);
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});

test("agent creation preserves the form when its result cannot be confirmed and does not auto-replay", async () => {
  const originalFetch = globalThis.fetch;
  const sent: Sent[] = [];
  let loseCreate = true;
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as Sent;
    sent.push(request);
    if (request.path === "/api/v1/agents" && request.method === "GET") return response(200, { items: [] });
    if (request.path === "/api/v1/agents" && request.method === "POST") {
      if (loseCreate) { loseCreate = false; throw new Error("connection lost after dispatch"); }
      return response(201, { id: "a2", name: "tester" });
    }
    throw new Error(`Unexpected request: ${request.method} ${request.path}`);
  };
  const view = setup();
  try {
    await act(async () => { view.root.render(createElement(AgentManagement)); await new Promise((resolve) => setTimeout(resolve, 0)); });
    await act(async () => { [...view.container.querySelectorAll("button")].find((button) => button.textContent === "New agent")!.click(); });
    const optional = view.container.querySelector(".agent-management-editor > details.agent-management-advanced") as HTMLDetailsElement;
    assert.equal(optional.open, false, "optional fields should not crowd the name-only creation flow");
    assert.equal((view.container.querySelector('[aria-label="Agent model"]') as HTMLInputElement).value, "");
    assert.match(view.container.textContent || "", /Leave blank to inherit the model selected for each conversation/);
    assert.match(view.container.textContent || "", /Desktop sessions always stay in their selected workspace/);
    await act(async () => { optional.querySelector("summary")!.click(); });
    await change(view.container, "Agent name", "tester");
    await change(view.container, "Agent model", "model-test");
    await change(view.container, "Agent system instructions", "Preserve this form");
    await act(async () => { (view.container.querySelector('[aria-label="Create agent"] button[type="submit"]') as HTMLButtonElement).click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.equal(sent.filter((request) => request.method === "POST").length, 1);
    assert.equal((view.container.querySelector('[aria-label="Agent name"]') as HTMLInputElement).value, "tester");
    assert.match(view.container.textContent || "", /Could not confirm the creation/);
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});

test("new agent creation needs only a name and keeps optional settings collapsed", async () => {
  const originalFetch = globalThis.fetch;
  const sent: Sent[] = [];
  let agents: Agent[] = [];
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as Sent;
    sent.push(request);
    if (request.path === "/api/v1/agents" && request.method === "GET") return response(200, { items: agents });
    if (request.path === "/api/v1/agents" && request.method === "POST") {
      const body = JSON.parse(request.body || "{}") as Omit<Agent, "id" | "created_at" | "updated_at">;
      agents = [{ ...body, id: "a-name-only", created_at: 1, updated_at: 1 }];
      return response(201, { id: "a-name-only", name: body.name });
    }
    throw new Error(`Unexpected request: ${request.method} ${request.path}`);
  };
  const view = setup();
  try {
    await act(async () => { view.root.render(createElement(AgentManagement)); await new Promise((resolve) => setTimeout(resolve, 0)); });
    await act(async () => { [...view.container.querySelectorAll("button")].find((button) => button.textContent === "New agent")!.click(); });
    const optional = view.container.querySelector(".agent-management-editor > details.agent-management-advanced") as HTMLDetailsElement;
    assert.equal(optional.open, false);
    assert.equal((view.container.querySelector('[aria-label="Create agent"] button[type="submit"]') as HTMLButtonElement).disabled, true);
    await change(view.container, "Agent name", "reviewer");
    assert.equal((view.container.querySelector('[aria-label="Create agent"] button[type="submit"]') as HTMLButtonElement).disabled, false);
    await act(async () => { (view.container.querySelector('[aria-label="Create agent"] button[type="submit"]') as HTMLButtonElement).click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    const body = JSON.parse(sent.find((request) => request.method === "POST")!.body || "{}") as Omit<Agent, "id" | "created_at" | "updated_at">;
    assert.deepEqual(body, { name: "reviewer", model: "", cwd: "", mode: "plan", system: "" });
    assert.match(view.container.textContent || "", /Agent created/);
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});

test("agent definitions can be created, duplicated, and deliberately deleted", async () => {
  const originalFetch = globalThis.fetch;
  let agents: Agent[] = [];
  const sent: Sent[] = [];
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as Sent;
    sent.push(request);
    if (request.path === "/api/v1/agents" && request.method === "GET") return response(200, { items: agents });
    if (request.path === "/api/v1/agents" && request.method === "POST") {
      const body = JSON.parse(request.body || "{}") as Omit<Agent, "id" | "created_at" | "updated_at">;
      agents = [...agents, { ...body, id: "a1", created_at: 1, updated_at: 1 }];
      return response(201, { id: "a1", name: body.name });
    }
    const duplicate = request.path.match(/^\/api\/v1\/agents\/([^/]+)\/duplicate$/);
    if (duplicate && request.method === "POST") {
      const source = agents.find((agent) => agent.name === decodeURIComponent(duplicate[1]));
      assert.ok(source);
      const name = (JSON.parse(request.body || "{}") as { to: string }).to;
      agents = [...agents, { ...source, id: "a2", name, created_at: 2, updated_at: 2 }];
      return response(201, { id: "a2", name });
    }
    const item = request.path.match(/^\/api\/v1\/agents\/([^/]+)$/);
    if (item && request.method === "DELETE") {
      agents = agents.filter((agent) => agent.name !== decodeURIComponent(item[1]));
      return response(204);
    }
    throw new Error(`Unexpected request: ${request.method} ${request.path}`);
  };
  const view = setup();
  try {
    await act(async () => { view.root.render(createElement(AgentManagement)); await new Promise((resolve) => setTimeout(resolve, 0)); });
    await act(async () => { [...view.container.querySelectorAll("button")].find((button) => button.textContent === "New agent")!.click(); });
    await act(async () => { (view.container.querySelector(".agent-management-editor > details.agent-management-advanced summary") as HTMLElement).click(); });
    await change(view.container, "Agent name", "reviewer");
    await change(view.container, "Agent model", "model-a");
    await change(view.container, "Agent system instructions", "Review changes");
    await act(async () => { (view.container.querySelector('[aria-label="Create agent"] button[type="submit"]') as HTMLButtonElement).click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.deepEqual(agents.map((agent) => agent.name), ["reviewer"]);

    await act(async () => { [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Duplicate")!.click(); });
    await change(view.container, "Duplicate agent name", "reviewer-copy");
    await act(async () => { [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Create duplicate")!.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.deepEqual(agents.map((agent) => agent.name), ["reviewer", "reviewer-copy"]);

    const reviewer = [...view.container.querySelectorAll("article")].find((row) => row.textContent?.includes("reviewer"))!;
    const deleteButton = [...reviewer.querySelectorAll("button")].find((button) => button.textContent === "Delete")!;
    await act(async () => { deleteButton.click(); });
    assert.equal([...reviewer.querySelectorAll("button")].some((button) => button.textContent === "Confirm delete"), true);
    await act(async () => { [...reviewer.querySelectorAll("button")].find((button) => button.textContent === "Confirm delete")!.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.deepEqual(agents.map((agent) => agent.name), ["reviewer-copy"]);
    assert.equal(sent.filter((request) => request.method === "DELETE").length, 1);
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});

test("an unknown delete result refreshes without leaving a one-click replay armed", async () => {
  const originalFetch = globalThis.fetch;
  const agents: Agent[] = [{ id: "a1", name: "reviewer", model: "model-a", cwd: "C:/repo", mode: "plan", system: "Review", created_at: 1, updated_at: 1 }];
  const deletes: string[] = [];
  let loseDelete = true;
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as Sent;
    if (request.path === "/api/v1/agents" && request.method === "GET") return response(200, { items: agents });
    if (request.path === "/api/v1/agents/reviewer" && request.method === "DELETE") {
      deletes.push(request.method);
      if (loseDelete) { loseDelete = false; throw new Error("connection lost before delete"); }
      return response(204);
    }
    throw new Error(`Unexpected request: ${request.method} ${request.path}`);
  };
  const view = setup();
  try {
    await act(async () => { view.root.render(createElement(AgentManagement)); await new Promise((resolve) => setTimeout(resolve, 0)); });
    const remove = () => [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Delete" || button.textContent === "Confirm delete")!;
    await act(async () => { remove().click(); });
    await act(async () => { remove().click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.equal(deletes.length, 1);
    assert.match(view.container.textContent || "", /Could not confirm deletion/);
    assert.equal([...view.container.querySelectorAll("button")].some((button) => button.textContent === "Confirm delete"), false);
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});
