import assert from "node:assert/strict";
import test from "node:test";
import React from "react";
import { JSDOM } from "jsdom";
import { createRoot } from "react-dom/client";
import { act } from "react";
import type { Approval, Run, RunDetail } from "../../api";
import { StoppedRunList } from "./StoppedRunList";

const run = { ID: "run-1", SessionID: "s", Status: "cancelled", Prompt: "Do it", CWD: "", Error: "", UpdatedAt: 1 } as Run;
const detail = (intents: RunDetail["intents"]): RunDetail => ({ run, intents, duration_ms: 10, pending: 0, tool_counts: {} });

function setup() {
  const dom = new JSDOM("<div id='root'></div>", { url: "http://localhost" });
  Object.assign(globalThis, { window: dom.window, document: dom.window.document, IS_REACT_ACT_ENVIRONMENT: true });
  Object.defineProperty(globalThis, "navigator", { configurable: true, value: dom.window.navigator });
  return { dom, root: createRoot(dom.window.document.getElementById("root")!) };
}

const settle = () => new Promise((resolve) => setTimeout(resolve, 0));

test("lists what a stopped run finished and what it left", async () => {
  const { dom, root } = setup();
  const approvals: Approval[] = [{ id: "a", run_id: "run-1", session: "s", tool: "bash", args: "{}", status: "expired" }];
  await act(async () => {
    root.render(<StoppedRunList
      run={run}
      steps={[{ step: "Read the code", status: "completed" }, { step: "Run the tests", status: "pending" }]}
      onLoadRunDetail={async () => detail([
        { id: "1", run_id: "run-1", session_id: "s", tool: "read_file", outcome: "success", started_at: 1, ended_at: 2 },
        { id: "2", run_id: "run-1", session_id: "s", tool: "edit_file", outcome: "", started_at: 1, ended_at: 0 },
      ])}
      onLoadExpiredApprovals={async () => approvals}
    />);
    await settle();
  });
  const text = dom.window.document.body.textContent || "";
  assert.match(text, /Before it stopped/);
  assert.match(text, /Done · 2/);
  assert.match(text, /Read the code/);
  assert.match(text, /Tools run: read_file/);
  assert.match(text, /Left · 3/);
  assert.match(text, /Run the tests/);
  assert.match(text, /Outcome unknown, check before running again: edit_file/);
  assert.match(text, /Not run, the approval expired: bash/);
  await act(async () => root.unmount());
  dom.window.close();
});

test("a failed read offers to try again, and an empty run shows nothing", async () => {
  const { dom, root } = setup();
  let calls = 0;
  await act(async () => {
    root.render(<StoppedRunList run={run} steps={[]} onLoadRunDetail={async () => { calls += 1; if (calls === 1) throw new Error("offline"); return detail([]); }} onLoadExpiredApprovals={async () => []} />);
    await settle();
  });
  assert.match(dom.window.document.querySelector("[role=alert]")?.textContent || "", /could not be read: offline/);
  await act(async () => {
    dom.window.document.querySelector<HTMLButtonElement>(".stopped-run-retry")!.dispatchEvent(new dom.window.MouseEvent("click", { bubbles: true }));
    await settle();
  });
  assert.equal(calls, 2);
  assert.equal(dom.window.document.querySelector(".stopped-run"), null);
  await act(async () => root.unmount());
  dom.window.close();
});
