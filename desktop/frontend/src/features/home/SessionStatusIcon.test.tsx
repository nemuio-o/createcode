import assert from "node:assert/strict";
import test from "node:test";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import SessionStatusIcon from "./SessionStatusIcon";
import type { SessionStatus } from "./sessionStatus";

const render = (status: SessionStatus, approvalCount = 0) => renderToStaticMarkup(createElement(SessionStatusIcon, { status, approvalCount }));

test("every status carries an English accessible name", () => {
  assert.match(render("approval", 2), /aria-label="Waiting for your approval \(2\)"/);
  assert.match(render("error"), /aria-label="Last run failed"/);
  assert.match(render("running"), /aria-label="Running"/);
  assert.match(render("queued"), /aria-label="Queued"/);
  assert.match(render("unread"), /aria-label="Finished with an unread update"/);
  assert.match(render("idle"), /aria-label="Idle"/);
});

test("approval renders the count in tabular numbers next to the hand icon", () => {
  const html = render("approval", 4);
  assert.match(html, /class="session-status-icon is-approval"/);
  assert.match(html, /<svg[^>]*aria-hidden="true"/);
  assert.match(html, /class="session-status-count"[^>]*>4</);
});

test("error uses the alert icon and the state class", () => {
  const html = render("error");
  assert.match(html, /class="session-status-icon is-error"/);
  assert.match(html, /<svg[^>]*aria-hidden="true"/);
  assert.doesNotMatch(html, /session-status-count/);
});

test("running, queued and idle render a single state marker", () => {
  for (const status of ["running", "queued", "idle"] as const) {
    const html = render(status);
    assert.match(html, new RegExp(`class="session-status-icon is-${status}"`));
    assert.doesNotMatch(html, /<svg/);
  }
});

test("finished with an unread update shows a done check, distinct from the running and queued markers", () => {
  const html = render("unread");
  assert.match(html, /class="session-status-icon is-unread"/);
  assert.match(html, /<svg/);
});
