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

test("4 long text and empty: long answers wrap inside the window and an empty thread says what to do", async ({ page }, testInfo) => {
  const f = new Findings(page, testInfo, "4-long-empty");
  await openApp(page);
  await page.getByRole("button", { name: "Create new thread" }).first().click();
  await f.inView(messageBox(page), "message box of an empty thread");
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

test("7 promote: a temporary thread moves its files into a project", async ({ page }, testInfo) => {
  const f = new Findings(page, testInfo, "7-promote");
  await openApp(page);
  await startTask(page, f, "Build", "WRITE_PROBE create a proposal note");
  await expect(page.getByRole("main").getByText("WRITE_DONE").first(), "the temporary thread finishes writing the file").toBeVisible({ timeout: 60_000 });
  const work = process.env.CC_E2E_WORK;
  if (!work) throw new Error("CC_E2E_WORK is not set by the e2e global setup");
  const added = await page.evaluate(async (projectPath) => {
    const response = await fetch("/desktop-api/connection");
    const connection = await response.json() as { csrfToken?: string };
    const envelope = await fetch("/desktop-api/request", {
      method: "POST",
      headers: { "Content-Type": "application/json", "X-CreateCode-CSRF": connection.csrfToken || "" },
      body: JSON.stringify({ method: "POST", path: "/api/v1/projects", body: JSON.stringify({ path: projectPath, name: "work" }), headers: { "Content-Type": "application/json", "Idempotency-Key": crypto.randomUUID() } }),
    }).then((result) => result.json()) as { status: number };
    return envelope.status;
  }, work);
  expect(added, "the fixture project is registered").toBe(201);
  await page.reload();
  await expect(page.getByRole("button", { name: /Notifications/ })).toBeAttached();
  const threadTab = page.getByRole("tab", { name: /WRITE_PROBE/ });
  if (!(await page.locator(".conversation-heading").isVisible().catch(() => false))) {
    if (await threadTab.isVisible().catch(() => false)) await threadTab.click();
    else {
      const nav = page.getByRole("button", { name: "Open navigation menu" });
      if (await nav.isVisible()) await nav.click();
      await page.locator(".session-link", { hasText: "WRITE_PROBE" }).first().click();
    }
  }
  await expect(page.locator(".conversation-heading")).toBeVisible();
  await page.getByRole("button", { name: "Thread options" }).click();
  const move = page.getByRole("button", { name: "Move to project…" });
  await expect(move).toBeVisible();
  await f.inView(move, "Move to project");
  await press(page, f, move, "Move to project");
  const dialog = page.locator(".promote-dialog");
  await expect(dialog).toBeVisible();
  await expect(dialog).toContainText("notes/proposal.txt", { timeout: 15_000 });
  await expect(dialog).toContainText(/cannot rewind to them/i);
  await expect(dialog).toContainText(/uncommitted changes/i);
  await f.inView(dialog, "move dialog");
  await f.noSidewaysScroll();
  await f.shot("promote-dialog.png");
  await f.axe("promote");
  const overwrite = dialog.getByRole("checkbox", { name: "Overwrite notes/proposal.txt" });
  if (await overwrite.isVisible().catch(() => false)) await overwrite.check();
  await press(page, f, dialog.getByRole("button", { name: "Move to project" }), "Confirm move to project");
  await expect(dialog).toContainText(/Moved the thread to/, { timeout: 30_000 });
  await expect(dialog).toContainText(/temporary folder was removed/i);
  await press(page, f, dialog.getByRole("button", { name: "Close", exact: true }), "Close dialog");
  await expect(dialog).toBeHidden();
  const { existsSync } = await import("node:fs");
  const { join } = await import("node:path");
  expect(existsSync(join(work, "notes", "proposal.txt")), "the file is copied into the project folder").toBe(true);
  await page.getByRole("button", { name: "Thread options" }).click();
  await expect(page.getByRole("button", { name: "Move to project…" })).toHaveCount(0);
  f.done();
});

test("6 trash: permanent delete and empty trash both ask before removing anything", async ({ page }, testInfo) => {
  const f = new Findings(page, testInfo, "6-trash");
  await openApp(page);
  for (const prompt of ["B1_TRASH_ONE", "B1_TRASH_TWO"]) {
    await page.getByRole("button", { name: "Create new thread" }).first().click();
    const box = page.getByRole("textbox", { name: "New task" });
    await expect(box).toBeVisible();
    await page.getByRole("combobox", { name: "Execution mode" }).selectOption({ label: "Ask" });
    await box.fill(prompt);
    await press(page, f, page.getByRole("button", { name: "Start task" }), "Start task");
    await expect(page.getByRole("textbox", { name: "Message" })).toBeAttached({ timeout: 45_000 });
    await expect(page.getByRole("main").getByText("FAKE_OK").first(), `the ${prompt} thread answers`).toBeVisible({ timeout: 60_000 });
  }
  const menu = page.getByRole("button", { name: "Open navigation menu" });
  if (await menu.isVisible()) await menu.click();
  await press(page, f, page.getByRole("button", { name: "Settings" }), "Settings");
  const categorySelect = page.getByRole("combobox", { name: "Settings categories" });
  if (await categorySelect.isVisible()) await categorySelect.selectOption("Sessions and data");
  else await press(page, f, page.getByRole("tab", { name: "Threads and data" }), "Threads and data");
  const scrollPress = async (locator: ReturnType<typeof page.locator>, what: string) => {
    await locator.scrollIntoViewIfNeeded();
    await press(page, f, locator, what);
  };
  for (const title of ["B1_TRASH_ONE", "B1_TRASH_TWO"]) {
    const activeRow = page.locator(".session-management-row", { hasText: title });
    await scrollPress(activeRow.getByRole("button", { name: "Move to trash" }), `move ${title} to trash`);
    await expect(page.locator(".session-management-row-block", { hasText: title })).toBeVisible({ timeout: 15_000 });
  }
  const trashRow = page.locator(".session-management-row-block", { hasText: "B1_TRASH_ONE" });
  const confirm = page.locator(".session-management-confirm");
  await scrollPress(trashRow.getByRole("button", { name: "Delete permanently" }), "Delete permanently");
  await expect(confirm).toBeVisible();
  await expect(confirm).toContainText(/cannot be undone/i);
  await f.inView(confirm, "permanent delete confirmation");
  await f.noSidewaysScroll();
  await f.shot("trash-confirm.png");
  await f.axe("trash");
  await scrollPress(confirm.getByRole("button", { name: "Cancel" }), "Cancel permanent delete");
  await expect(confirm).toBeHidden();
  await expect(trashRow).toBeVisible();
  await scrollPress(trashRow.getByRole("button", { name: "Delete permanently" }), "Delete permanently");
  await scrollPress(confirm.getByRole("button", { name: "Delete permanently" }), "Confirm permanent delete");
  await expect(page.locator(".session-management-row-block", { hasText: "B1_TRASH_ONE" })).toHaveCount(0);
  await expect(page.locator(".session-management-row-block", { hasText: "B1_TRASH_TWO" })).toBeVisible();
  await scrollPress(page.locator(".session-management-group-header button"), "Empty trash");
  await expect(confirm).toBeVisible();
  await expect(confirm).toContainText(/cannot be undone/i);
  await scrollPress(confirm.getByRole("button", { name: "Empty trash" }), "Confirm empty trash");
  await expect(page.getByText("Trash is empty.")).toBeVisible({ timeout: 15_000 });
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
    if (el.id === first) break;
    if (!first) first = el.id;
    if (!el.inView) f.note("focus-outside-window", el.id);
    if (!el.ring) f.note("focus-ring-missing", el.id);
    if (el.name === "Approve plan") reachedApprove = true;
  }
  if (!reachedApprove) f.note("tab-does-not-reach", "Approve plan");
  await f.shot("keyboard.png");
  f.done();
});

test("8 text size: extra large enlarges text, survives reload, and returns to standard", async ({ page }, testInfo) => {
  const f = new Findings(page, testInfo, "8-text-size");
  await openApp(page);
  const openSettings = async () => {
    const menu = page.getByRole("button", { name: "Open navigation menu" });
    if (await menu.isVisible().catch(() => false)) await menu.click();
    await page.getByRole("button", { name: "Settings", exact: true }).click();
    const categorySelect = page.getByRole("combobox", { name: "Settings categories" });
    if (await categorySelect.isVisible().catch(() => false)) await categorySelect.selectOption("Appearance");
    else await press(page, f, page.getByRole("tab", { name: "Appearance" }), "Appearance");
  };
  const headingSize = () => page.locator(".settings-dialog .dialog-header h2").evaluate((el) => parseFloat(getComputedStyle(el).fontSize));
  const scale = () => page.evaluate(() => document.documentElement.style.getPropertyValue("--app-text-scale"));
  await openSettings();
  const sizeSelect = page.getByRole("combobox", { name: "Text size" });
  await expect(sizeSelect, "the text size control is in Appearance").toBeVisible();
  await expect(sizeSelect).toHaveValue("100");
  await f.inView(sizeSelect, "Text size");
  const before = await headingSize();
  await sizeSelect.selectOption("130");
  await expect.poll(scale).toBe("1.3");
  const larger = await headingSize();
  expect(larger, "text grows when extra large is chosen").toBeGreaterThan(before);
  await expect(page.getByText("To zoom the whole screen, use Ctrl + / - (⌘ + / - on macOS).")).toBeVisible();
  await f.noSidewaysScroll();
  await f.shot("text-size-130.png");
  await page.reload();
  await expect(page.getByRole("button", { name: /Notifications/ })).toBeAttached();
  await expect.poll(scale, "the chosen size is applied after reload").toBe("1.3");
  expect(await page.evaluate(() => parseFloat(getComputedStyle(document.body).fontSize))).toBeGreaterThan(13);
  await openSettings();
  const restoredSelect = page.getByRole("combobox", { name: "Text size" });
  await expect(restoredSelect, "the select keeps the saved value after reload").toHaveValue("130");
  await restoredSelect.selectOption("100");
  await expect.poll(scale).toBe("1");
  expect(await headingSize()).toBeLessThan(larger);
  f.done();
});

test("9 delete while running: asks first, keeps the run on Cancel, stops it on confirmation", async ({ page }, testInfo) => {
  const f = new Findings(page, testInfo, "9-delete-running");
  await startTask(page, f, "Build", "SLOW_PROBE delete me");
  const stop = page.getByRole("button", { name: "Stop current run" });
  await expect(stop, "the run is running").toBeAttached({ timeout: 45_000 });
  const menu = page.getByRole("button", { name: "Open navigation menu" });
  if (await menu.isVisible()) await menu.click();
  const expand = page.getByRole("button", { name: "Expand sidebar" });
  if (await expand.isVisible()) await expand.click();
  const trash = page.locator('.session-trash[title^="Running"]').first();
  await trash.scrollIntoViewIfNeeded();
  await press(page, f, trash, "Move to the trash");
  const question = page.getByRole("alertdialog");
  await expect(question).toContainText("is running. Stop the run and move the thread to the trash?");
  await f.inView(question, "running thread question");
  await f.noSidewaysScroll();
  await f.shot("running-question.png");
  await f.axe("running-question");
  await press(page, f, question.getByRole("button", { name: "Cancel" }), "Cancel");
  await expect(question).toBeHidden();
  await expect(trash, "Cancel leaves the run running").toBeVisible();
  await press(page, f, trash, "Move to the trash again");
  await press(page, f, question.getByRole("button", { name: "Stop and move to trash" }), "Stop and move to trash");
  await expect(page.getByText("is in the trash.")).toBeVisible({ timeout: 20_000 });
  await expect(question).toBeHidden();
  f.done();
});

test("10 thread details: a tab of the work panel, or kept above the tabs, with items the user chooses", async ({ page }, testInfo) => {
  const f = new Findings(page, testInfo, "10-details");
  await startTask(page, f, "Build", "PLAN_PROBE show the steps");
  await expect(page.getByRole("button", { name: "Stop current run" })).toBeHidden({ timeout: 45_000 });
  const show = page.getByRole("button", { name: "Show workspace" });
  if (await show.isVisible()) await press(page, f, show, "Show workspace");
  const tab = page.getByRole("tab", { name: "Overview" });
  await f.inView(tab, "Overview tab");
  await tab.click();
  const details = page.getByRole("region", { name: "Thread details" });
  await expect(details.getByRole("group", { name: "Checklist" })).toBeVisible();
  await expect(details.getByRole("group", { name: "Context and usage" })).toContainText("tokens");
  await expect(page.locator(".plan-steps-card"), "beside the chat the checklist is said once").toHaveCount((page.viewportSize()?.width ?? 0) >= 1528 ? 0 : 1);
  await f.noSidewaysScroll();
  await f.shot("details-tab.png");
  await f.axe("details-tab");

  await press(page, f, details.getByRole("button", { name: "Edit" }), "Edit");
  await details.getByRole("switch", { name: "Goal" }).click();
  await details.getByRole("switch", { name: "Disk space" }).click();
  await details.getByRole("button", { name: /^Move Disk space/ }).press("ArrowUp");
  await expect(details.getByRole("status")).toContainText("Disk space: position");
  await f.shot("details-edit.png");
  await f.axe("details-edit");
  await details.getByRole("button", { name: "Done" }).click();
  await expect(details.getByRole("group", { name: "Disk space" })).toBeVisible();

  const pin = details.getByRole("button", { name: "Keep above the tabs" });
  if ((page.viewportSize()?.height ?? 0) < 640) await expect(pin, "a low window has no room for two parts").toBeHidden();
  else {
    await press(page, f, pin, "Keep above the tabs");
    await expect(tab).toBeHidden();
    const size = page.getByRole("slider", { name: "Height of the overview" });
    const before = (await details.boundingBox())!.height;
    await size.press("ArrowDown");
    await expect.poll(async () => (await details.boundingBox())!.height).toBeGreaterThan(before);
    const line = (await size.boundingBox())!;
    await page.mouse.move(line.x + 60, line.y + line.height / 2);
    await page.mouse.down();
    await page.mouse.move(line.x + 60, line.y - 120, { steps: 4 });
    await page.mouse.up();
    await expect.poll(async () => (await details.boundingBox())!.height).toBeLessThan(before);
    await f.noSidewaysScroll();
    await f.shot("details-top.png");
    await f.axe("details-top");
    await page.reload();
    const again = page.getByRole("button", { name: "Show workspace" });
    await expect(page.getByRole("textbox", { name: "Message" })).toBeAttached();
    if (await again.isVisible()) await again.click();
    await expect(size, "the place is remembered").toBeAttached();
    await details.getByRole("button", { name: "Show as a tab" }).click();
    await expect(tab).toHaveAttribute("aria-selected", "true");
  }
  await page.getByRole("button", { name: "Close Overview tab" }).click();
  await expect(details).toBeHidden();
  await page.getByRole("button", { name: /^Overview/ }).click();
  await expect(details).toBeVisible();
  f.done();
});
