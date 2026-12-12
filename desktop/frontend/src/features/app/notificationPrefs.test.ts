import assert from "node:assert/strict";
import test from "node:test";
import {
  DEFAULT_NOTIFICATION_PREFS,
  parseNotificationPrefs,
  serializeNotificationPrefs,
} from "./notificationPrefs.ts";

test("defaults are off with both events enabled", () => {
  assert.deepEqual(DEFAULT_NOTIFICATION_PREFS, { enabled: false, runFinished: true, approvalNeeded: true });
  assert.deepEqual(parseNotificationPrefs(null), DEFAULT_NOTIFICATION_PREFS);
});

test("bad JSON and unknown shapes fall back to defaults", () => {
  assert.deepEqual(parseNotificationPrefs("{not json"), DEFAULT_NOTIFICATION_PREFS);
  assert.deepEqual(parseNotificationPrefs("42"), DEFAULT_NOTIFICATION_PREFS);
});

test("known booleans are read and unknown fields ignored", () => {
  const parsed = parseNotificationPrefs(
    JSON.stringify({ enabled: true, runFinished: false, approvalNeeded: true, extra: "x" }),
  );
  assert.deepEqual(parsed, { enabled: true, runFinished: false, approvalNeeded: true });
});

test("serialize round-trips through the parser", () => {
  const prefs = { enabled: true, runFinished: false, approvalNeeded: true };
  assert.deepEqual(parseNotificationPrefs(serializeNotificationPrefs(prefs)), prefs);
});
