import { test } from "node:test";
import assert from "node:assert/strict";
import { JSDOM } from "jsdom";
import { DOUBLE_ESCAPE_MS, escapeAction, escapeOwnedElsewhere } from "./escapeKeys";
import { rewindRequest, rewindSummary } from "./rewindPreview";
import { rewindPoints } from "./RewindPicker";
import { retryOffer, retryReasonText, timeLimitText } from "./runResume";
import { isRunTimeLimit, runTimeoutSeconds } from "../settings/RunTimeLimitSettings";
import type { Run } from "../../api";

const t = (en: string) => en;
const failed: Run = { ID: "r1", SessionID: "s", Status: "failed", Prompt: "p", CWD: "/w", Error: "boom", UpdatedAt: 1 };

test("Esc stops an active run and never arms the double press", () => {
  assert.equal(escapeAction({ now: 1000, lastIdlePress: 900, running: true }), "stop");
  assert.equal(escapeAction({ now: 1000, lastIdlePress: 0, running: false }), "none");
  assert.equal(escapeAction({ now: 1000 + DOUBLE_ESCAPE_MS, lastIdlePress: 1000, running: false }), "rewind");
  assert.equal(escapeAction({ now: 1001 + DOUBLE_ESCAPE_MS, lastIdlePress: 1000, running: false }), "none");
});

test("rewind requests name the granularity", () => {
  assert.deepEqual(rewindRequest(3, "preview"), { message: 3, dryRun: true, mode: "both" });
  assert.deepEqual(rewindRequest(3, "messages-and-files"), { message: 3, mode: "both" });
  assert.deepEqual(rewindRequest(3, "messages-only"), { message: 3, mode: "conversation" });
  assert.deepEqual(rewindRequest(3, "files-only"), { message: 3, mode: "code" });
  assert.match(rewindSummary({ removed_messages: 0, files_skipped: false, files_restored: 2, files_deleted: 1, conversation_only: false, code_only: true, dry_run: false }), /Conversation kept; 2 file/);
});

test("rewind points list user requests newest first and skip the first message seq", () => {
  const points = rewindPoints([
    { Seq: 0, Message: { role: "user", content: "first" } },
    { Seq: 1, Message: { role: "assistant", content: "ok" } },
    { Seq: 2, Message: { role: "user", content: " second " } },
    { Seq: 3, Message: { role: "user", content: "   " } },
  ]);
  assert.deepEqual(points, [{ seq: 2, text: "second" }]);
});

test("retry offer follows the server and admits when it is unknown", () => {
  assert.equal(retryOffer({ ...failed, Status: "completed" }, { eligible: true }), null);
  assert.equal(retryOffer(failed, undefined), null);
  assert.deepEqual(retryOffer(failed, null), { kind: "unknown" });
  assert.deepEqual(retryOffer(failed, { eligible: true, failed_tool: "bash" }), { kind: "button", failedTool: "bash" });
  assert.deepEqual(retryOffer(failed, { eligible: false, reason: "already_retried", retried_run_id: "r2" }), { kind: "retried", runID: "r2" });
  assert.deepEqual(retryOffer(failed, { eligible: false, reason: "newer_run" }), { kind: "blocked", reason: "newer_run" });
  assert.equal(retryOffer(failed, { eligible: false, reason: "use_resume" }), null);
  assert.match(retryReasonText("open_intents", t), /outcome is still unknown/);
});

test("time limit stop reads as such", () => {
  assert.equal(timeLimitText(failed, t), "");
  assert.equal(timeLimitText({ ...failed, StopReason: "wall-clock", TimeoutMS: 30 * 60000 }, t), "Stopped at the 30-minute time limit.");
  assert.equal(timeLimitText({ ...failed, StopReason: "wall-clock" }, t), "Stopped at the time limit.");
});

test("run time limit choices map to timeoutSeconds", () => {
  assert.equal(runTimeoutSeconds(0), 0);
  assert.equal(runTimeoutSeconds(30), 1800);
  assert.equal(runTimeoutSeconds(7), 0);
  assert.equal(isRunTimeLimit(240), true);
  assert.equal(isRunTimeLimit("30"), false);
});

test("Escape belongs to whatever is open above the thread, not to the run", () => {
  const { document } = new JSDOM("<main></main>").window;
  const main = document.querySelector("main")!;
  assert.equal(escapeOwnedElsewhere(document), false);
  for (const open of [
    '<section role="dialog" aria-label="Notifications"></section>', '<div role="menu"></div>', '<div role="alertdialog"></div>',
    '<div class="fork-confirm"></div>', '<div class="regenerate-confirm"></div>', '<p class="composer-override-popover"></p>', '<div class="task-starter-options"></div>',
  ]) {
    main.innerHTML = open;
    assert.equal(escapeOwnedElsewhere(document), true, open);
  }
});
