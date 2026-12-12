// The five check scenarios (improvement plan section 3, DESIGN.md 9), run on each
// of the 8 reference windows. They record how the app behaves today: what a
// person cannot see or reach is a finding (compared with known-findings.json), and
// the scenario carries on the way a person would. Layout fixes come in later PRs.
// Fake-model signals: .claude/skills/cc-design-verify/scripts/design_env.py.
import { expect, test } from "@playwright/test";
import { cleanUp, Findings, messageBox, openApp, press, startTask } from "./helpers.ts";

test.afterEach(async ({ page }, testInfo) => { await cleanUp(page, testInfo); });

test("1 decision waiting: plan approval and command approval can be decided where they appear", async ({ page }, testInfo) => {
  const f = new Findings(page, testInfo, "1-decision");
  await startTask(page, f, "Plan", "SUBMIT_PROBE add a greeting helper");
  const approve = page.getByRole("button", { name: "Approve plan" });
  await expect(approve, "the plan reaches the decision box").toBeAttached({ timeout: 45_000 });
  await f.inView(approve, "Approve plan");
  await f.inView(page.getByRole("button", { name: "Request changes" }), "Request changes");
  const reject = page.getByRole("button", { name: "Reject", exact: true });
  await f.inView(reject, "Reject");
  await f.inView(messageBox(page), "message box");
  await f.noSidewaysScroll();
  await f.shot("plan-waiting.png");
  await f.axe("plan-waiting");
  await press(page, f, reject, "Reject");
  await expect(approve, "a rejected plan leaves the decision box").toBeHidden();

  await startTask(page, f, "Build", "BASH_PROBE git push origin main");
  const allow = page.getByRole("button", { name: "Allow once" });
  await expect(allow, "the command reaches the decision box").toBeAttached({ timeout: 45_000 });
  await f.inView(allow, "Allow once");
  const deny = page.getByRole("button", { name: "Deny", exact: true });
  await f.inView(deny, "Deny");
  await f.inView(messageBox(page), "message box");
  await f.noSidewaysScroll();
  await f.shot("command-waiting.png");
  await f.axe("command-waiting");
  await press(page, f, deny, "Deny");
  await expect(allow, "a denied command leaves the decision box").toBeHidden();
  f.done();
});

test("2 running, then stopped: the stop control is in view and the result says it stopped", async ({ page }, testInfo) => {
  const f = new Findings(page, testInfo, "2-stop");
  await startTask(page, f, "Build", "SLOW_PROBE");
  const stop = page.getByRole("button", { name: "Stop current run" });
  await expect(stop, "the run is running").toBeAttached({ timeout: 45_000 });
  await f.inView(messageBox(page), "message box while running");
  await f.shot("running.png");
  await f.axe("running");
  await press(page, f, stop, "Stop current run");
  await expect(stop, "the run stops").toBeHidden({ timeout: 45_000 });
  const said = await page.getByRole("main").getByText(/cancel|stopped/i).first().isVisible().catch(() => false);
  if (!said) f.note("stop-not-labelled-as-stopped", "conversation");
  await f.inView(messageBox(page), "message box after stopping");
  await f.noSidewaysScroll();
  await f.shot("stopped.png");
  await f.axe("stopped");
  f.done();
});

test("3 failed, then continued: the failure is shown and the same conversation carries on", async ({ page }, testInfo) => {
  const f = new Findings(page, testInfo, "3-retry");
  await startTask(page, f, "Ask", "FAIL_PROBE summarise the README");
  await expect(page.getByRole("main").getByText(/fail|error|rejected/i).first(), "the failure is shown").toBeVisible({ timeout: 45_000 });
  const box = messageBox(page);
  await f.inView(box, "message box after a failure");
  await f.shot("failed.png");
  await f.axe("failed");
  await box.fill("RETRY_PROBE continue from the failed step");
  await press(page, f, page.getByRole("button", { name: "Send message" }), "Send message");
  try {
    await expect(box, "the follow-up leaves the message box").toHaveValue("", { timeout: 15_000 });
  } catch {
    f.annotate("follow-up-not-sent", "the follow-up stayed in the message box; sent again");
    await press(page, f, page.getByRole("button", { name: "Send message" }), "Send message");
  }
  await expect(page.getByRole("main").getByText("FAKE_OK").first(), "the follow-up answers in the same conversation").toBeVisible({ timeout: 60_000 });
  await expect(page.getByRole("main").getByText(/FAIL_PROBE summarise the README/).first(), "the failed request is still in the thread").toBeAttached();
  await f.shot("continued.png");
  f.done();
});

test("4 long text and empty: long answers wrap inside the window and an empty section says what to do", async ({ page }, testInfo) => {
  const f = new Findings(page, testInfo, "4-long-empty");
  await openApp(page);
  await page.getByRole("button", { name: "Create new section" }).first().click();
  await f.inView(messageBox(page), "message box of an empty section");
  await f.noSidewaysScroll();
  await f.shot("empty-section.png");
  await f.axe("empty-section");

  await startTask(page, f, "Ask", "LONG_PROBE explain the change");
  await expect(page.getByRole("main").getByText(/deliberately long/).first(), "the long answer arrives").toBeAttached({ timeout: 45_000 });
  await f.inView(messageBox(page), "message box under a long answer");
  await f.noSidewaysScroll();
  await f.shot("long-answer.png");
  await f.axe("long-answer");
  f.done();
});

test("5 keyboard only: Tab reaches the decision, and every stop shows a visible focus ring inside the window", async ({ page }, testInfo) => {
  const f = new Findings(page, testInfo, "5-keyboard");
  await startTask(page, f, "Plan", "SUBMIT_PROBE add a greeting helper");
  await expect(page.getByRole("button", { name: "Approve plan" })).toBeAttached({ timeout: 45_000 });
  await page.locator("body").click({ position: { x: 1, y: 1 } });
  let reachedApprove = false;
  let first = "";
  for (let i = 0; i < 400 && !reachedApprove; i++) {
    await page.keyboard.press("Tab");
    const el = await page.evaluate(() => {
      const el = document.activeElement as HTMLElement | null;
      if (!el || el === document.body) return null;
      const r = el.getBoundingClientRect();
      const s = getComputedStyle(el);
      const ring = (s.outlineStyle !== "none" && parseFloat(s.outlineWidth) > 0) || (!!s.boxShadow && s.boxShadow !== "none");
      const name = (el.getAttribute("aria-label") || el.textContent || "").trim().replace(/\s+/g, " ").slice(0, 40);
      return {
        id: `${el.tagName.toLowerCase()}${el.getAttribute("role") ? `[${el.getAttribute("role")}]` : ""} "${name}"`,
        name,
        ring,
        inView: r.width > 0 && r.height > 0 && r.bottom > 0 && r.right > 0 && r.top < innerHeight && r.left < innerWidth,
      };
    });
    if (!el) continue;
    if (el.id === first) break; // went all the way round
    if (!first) first = el.id;
    if (!el.inView) f.note("focus-outside-window", el.id);
    if (!el.ring) f.note("focus-ring-missing", el.id);
    if (el.name === "Approve plan") reachedApprove = true;
  }
  if (!reachedApprove) f.note("tab-does-not-reach", "Approve plan");
  await f.shot("keyboard.png");
  f.done();
});
