import assert from "node:assert/strict";
import test from "node:test";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import SessionStatusIcon from "./SessionStatusIcon";
import { NOTHING_WAITING } from "../app/waiting";
import type { SessionStatus } from "./sessionStatus";

const render = (status: SessionStatus, plan = 0, approval = 0) => renderToStaticMarkup(createElement(SessionStatusIcon, { status, waiting: { ...NOTHING_WAITING, plan, approval } }));

test("every status carries an English accessible name", () => {
  assert.match(render("waiting", 1), /aria-label="Waiting for you: Plan"/);
  assert.match(render("error"), /aria-label="Last run failed"/);
  assert.match(render("unknown"), /class="session-status-icon is-unknown"[^>]*aria-label="Outcome of the last run is unknown"/);
  assert.match(render("running"), /aria-label="Running"/);
  assert.match(render("queued"), /aria-label="Waiting"/);
  assert.match(render("unread"), /aria-label="Finished with an unread update"/);
  assert.match(render("idle"), /aria-label="Not running"/);
});

test("waiting for a decision renders the count in tabular numbers next to the hand icon", () => {
  const html = render("waiting", 1, 3);
  assert.match(html, /class="session-status-icon is-waiting"/);
  assert.match(html, /<svg[^>]*aria-hidden="true"/);
  assert.match(html, /class="session-status-count"[^>]*>4</);
});

test("error is a plain circle with its own class and a spoken name", () => {
  const html = render("error");
  assert.match(html, /class="session-status-icon is-error"/);
  assert.match(html, /role="img" aria-label="[^"]+" title="[^"]+"/);
  assert.doesNotMatch(html, /<svg/);
  assert.doesNotMatch(html, /session-status-count/);
});

test("running, queued and idle render a single state marker", () => {
  for (const status of ["running", "queued", "idle"] as const) {
    const html = render(status);
    assert.match(html, new RegExp(`class="session-status-icon is-${status}"`));
    assert.doesNotMatch(html, /<svg/);
  }
});

test("finished with an unread update is a plain circle, distinct from the running and queued markers", () => {
  const html = render("unread");
  assert.match(html, /class="session-status-icon is-unread"/);
  assert.match(html, /role="img" aria-label="[^"]+" title="[^"]+"/);
  assert.doesNotMatch(html, /<svg/);
});
