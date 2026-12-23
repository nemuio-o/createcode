import assert from "node:assert/strict";
import test from "node:test";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { JSDOM } from "jsdom";
import type { Notice } from "../../api";
import NotificationsPopover from "./NotificationsPopover";

test("notification popover manually links distinct same-session failures and allows unlinking", async () => {
  const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
  Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, IS_REACT_ACT_ENVIRONMENT: true });
  const notices: Notice[] = [
    { id: 1, session: "s-1", type: "run.failure", payload: "Build failed", created_at: 10, read_at: 0, category: "run_failure", incident_id: "run:1", opened_at: 10, resolved_at: 0 },
    { id: 2, session: "s-1", type: "run.failure", payload: "Build failed again", created_at: 20, read_at: 0, category: "run_failure", incident_id: "run:2", opened_at: 20, resolved_at: 0 },
    { id: 3, session: "s-2", type: "run.failure", payload: "Build failed", created_at: 30, read_at: 0, category: "run_failure", incident_id: "run:3", opened_at: 30, resolved_at: 0 },
    { id: 4, session: "s-1", type: "approval", payload: "Approve command", created_at: 40, read_at: 0, category: "approval", incident_id: "approval:1", opened_at: 40, resolved_at: 0 },
    { id: 5, session: "s-1", type: "run.failure", payload: "Build failed once more", created_at: 50, read_at: 0, category: "run_failure", incident_id: "run:5", opened_at: 50, resolved_at: 0 },
  ];
  const linked: Array<[number, number]> = [];
  const unlinked: number[] = [];
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  const props = {
    notices,
    onReadNotice: async () => {},
    onReadAll: async () => {},
    onCorrelate: async (source: Notice, target: Notice) => { linked.push([source.id, target.id]); return true; },
    onUnlink: async (notice: Notice) => { unlinked.push(notice.id); return true; },
  };
  try {
    await act(async () => root.render(createElement(NotificationsPopover, props)));
    await act(async () => container.querySelector<HTMLButtonElement>(".header-notifications")!.click());
    let actions = [...document.querySelectorAll<HTMLButtonElement>(".notification-correlation-action")];
    assert.equal(actions.length, 4, "approval events do not offer incident correlation");
    await act(async () => document.querySelector<HTMLButtonElement>('[data-notice-id="1"] .notification-correlation-action')!.click());
    const sameSessionTarget = document.querySelector<HTMLButtonElement>('[data-notice-id="2"] .notification-correlation-action')!;
    const otherSessionTarget = document.querySelector<HTMLButtonElement>('[data-notice-id="3"] .notification-correlation-action')!;
    assert.equal(sameSessionTarget.disabled, false, "another failure in the same thread can complete the link");
    assert.equal(otherSessionTarget.disabled, true, "a failure in a different thread cannot be linked");
    await act(async () => { sameSessionTarget.click(); await Promise.resolve(); });
    assert.deepEqual(linked, [[1, 2]]);
    assert.match(document.querySelector(".notification-correlation-status")?.textContent ?? "", /linked as a recurrence/i);

    const linkedNotices = notices.map((notice) => notice.id <= 2 ? { ...notice, correlation_id: "corr:explicit" } : notice);
    await act(async () => root.render(createElement(NotificationsPopover, { ...props, notices: linkedNotices })));
    const newOccurrence = document.querySelector<HTMLButtonElement>('[data-notice-id="5"] .notification-correlation-action');
    assert.ok(newOccurrence);
    await act(async () => newOccurrence!.click());
    const existingGroupTarget = document.querySelector<HTMLButtonElement>('[data-notice-id="1"] .notification-correlation-action');
    assert.ok(existingGroupTarget);
    assert.equal(existingGroupTarget.textContent, "Add to recurrence", "a linked incident can be selected as the destination group");
    await act(async () => { existingGroupTarget!.click(); await Promise.resolve(); });
    assert.deepEqual(linked, [[1, 2], [5, 1]], "a new failure can be added to an existing recurrence group");
    assert.deepEqual(unlinked, [], "adding an occurrence does not unlink the existing group");

    const unlink = document.querySelector<HTMLButtonElement>('[data-notice-id="1"] .notification-correlation-action');
    assert.ok(unlink);
    await act(async () => { unlink!.click(); await Promise.resolve(); });
    assert.deepEqual(unlinked, [1]);
  } finally {
    await act(async () => root.unmount());
    container.remove();
    dom.window.close();
  }
});

test("notification popover shows interrupted runs with their thread title", async () => {
  const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
  Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, IS_REACT_ACT_ENVIRONMENT: true });
  const notices: Notice[] = [
    { id: 7, session: "s-9", type: "run.interrupted", payload: "server text", created_at: 10, read_at: 0, category: "run_failure", incident_id: "run:run_9", opened_at: 10, resolved_at: 0 },
  ];
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => root.render(createElement(NotificationsPopover, {
      notices,
      onReadNotice: async () => {},
      onReadAll: async () => {},
      onCorrelate: async () => true,
      onUnlink: async () => true,
      threadTitle: (id: string) => (id === "s-9" ? "Release checklist" : undefined),
    })));
    await act(async () => container.querySelector<HTMLButtonElement>(".header-notifications")!.click());
    const row = document.querySelector('[data-notice-id="7"]')!;
    assert.match(row.textContent ?? "", /stopped before its result was saved/);
    assert.doesNotMatch(row.textContent ?? "", /server text/);
    assert.equal(row.querySelector("strong")?.textContent, "Release checklist", "the thread comes first");
    assert.match(row.querySelector("small")?.textContent ?? "", /^Outcome unknown · /);
  } finally {
    await act(async () => root.unmount());
    container.remove();
    dom.window.close();
  }
});