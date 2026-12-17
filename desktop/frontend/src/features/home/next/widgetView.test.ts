import assert from "node:assert/strict";
import test from "node:test";
import { WIDGET_KINDS } from "./widgetKinds";
import type { NextHomeActions, NextHomeData } from "./widgetTypes";
import { feedPathsFor, widgetImpl, widgetView } from "./widgetView";

const t = (english: string) => english;
const actions: NextHomeActions = { openSession: () => {}, newSection: () => {}, refresh: () => {} };
const data: NextHomeData = {
  approvals: [], runs: [], sessions: [], projects: [], notices: [], approvalsState: "ready", questionsState: "ready", noticesState: "ready",
  loading: false, runState: "ready", connected: true, now: Date.UTC(2026, 11, 15, 12),
  git: {}, gitFor: () => ({ state: "not-git" }), github: { state: "none" }, githubFor: () => ({ state: "none" }), feeds: {}, project: "", changesProject: "", server: "http://127.0.0.1:8090",
};

test("every kind has an implementation in its family module", () => {
  for (const kind of WIDGET_KINDS) assert.ok(widgetImpl(kind.id), `${kind.id} is implemented`);
});

test("every kind renders a view at its min, default and max size without throwing", () => {
  for (const kind of WIDGET_KINDS) {
    for (const cells of [kind.min, kind.size, kind.max]) {
      const view = widgetView(kind.id, { cells, data, actions, t, language: "en" });
      assert.ok(["loading", "ready", "empty", "unavailable", "failed"].includes(view.state), `${kind.id} ${cells.w}x${cells.h}`);
    }
    assert.ok(Array.isArray(feedPathsFor(kind.id, { project: "", latestSession: "", recentSessions: [], feeds: {} })));
  }
});
