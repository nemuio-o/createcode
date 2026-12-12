import { existsSync, readFileSync, writeFileSync } from "node:fs";
import { join, resolve } from "node:path";
import { expect, type Locator, type Page, type TestInfo } from "@playwright/test";
import AxeBuilder from "@axe-core/playwright";

/**
 * Findings that existed when the checks were introduced, per window, scenario and
 * finding, with the number of distinct elements. New findings fail; fixed ones fail
 * until removed with E2E_KNOWN=prune. E2E_KNOWN=write records the current findings
 * and needs the user's approval (DESIGN.md 9).
 */
const KNOWN_PATH = resolve(import.meta.dirname, "known-findings.json");
const readKnown = (): Record<string, number> => (existsSync(KNOWN_PATH) ? JSON.parse(readFileSync(KNOWN_PATH, "utf8")) : {});
const writeKnown = (data: Record<string, number>) =>
  writeFileSync(KNOWN_PATH, JSON.stringify(Object.fromEntries(Object.entries(data).sort(([a], [b]) => a.localeCompare(b))), null, 2) + "\n");

/** Repeated rows (sidebar sessions, tabs) differ only by position; count them once so the list does not drift with data. */
const normalise = (target: string) => target.replace(/:nth-child\(\d+\)|:nth-of-type\(\d+\)/g, "").replace(/\d{2,}/g, "#");

export class Findings {
  private items: Record<string, Set<string>> = {};
  constructor(private page: Page, private testInfo: TestInfo, private scenario: string) {}

  /** Intermittent app issues: shown in the report, not compared with the known list. */
  annotate(type: string, description: string) {
    this.testInfo.annotations.push({ type, description });
  }

  note(kind: string, where: string) {
    (this.items[kind] ??= new Set()).add(normalise(where));
  }

  /** The control a person needs must be visible, inside the window and not covered by another surface. */
  async inView(locator: Locator, what: string): Promise<boolean> {
    try { await locator.waitFor({ state: "visible", timeout: 15_000 }); } catch { this.note("not-visible", what); return false; }
    if (!(await locator.isVisible())) { this.note("not-visible", what); return false; }
    const ok = await locator.evaluate((el) => {
      const r = el.getBoundingClientRect();
      if (r.bottom <= 0 || r.right <= 0 || r.top >= innerHeight || r.left >= innerWidth) return "outside";
      const x = Math.min(Math.max(r.left + r.width / 2, 0), innerWidth - 1);
      const y = Math.min(Math.max(r.top + r.height / 2, 0), innerHeight - 1);
      const top = document.elementFromPoint(x, y);
      return top && (el === top || el.contains(top)) ? "ok" : "covered";
    });
    if (ok === "outside") this.note("outside-window", what);
    if (ok === "covered") this.note("covered", what);
    return ok === "ok";
  }

  async noSidewaysScroll() {
    const overflow = await this.page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
    if (overflow > 0) this.note("page-scrolls-sideways", "document");
  }

  /** axe on the real render, including colour contrast (light theme). */
  async axe(screen: string) {
    // Scan the settled screen, not the brief "sending" placeholder of a new prompt.
    await this.page.locator(".pending-prompt").first().waitFor({ state: "detached", timeout: 15_000 }).catch(() => {});
    const result = await new AxeBuilder({ page: this.page })
      .withTags(["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa", "best-practice"])
      .analyze();
    for (const v of result.violations) for (const n of v.nodes) this.note(`axe:${screen}:${v.id}`, String(n.target.join(" ")));
    await this.testInfo.attach(`axe-${screen}.json`, { body: JSON.stringify(result.violations, null, 2), contentType: "application/json" });
    // CC_E2E_AXE_DUMP=<dir> also writes the full results there, to see which element each finding is.
    const dump = process.env.CC_E2E_AXE_DUMP;
    if (dump) writeFileSync(join(dump, `${this.testInfo.project.name}-${screen}.json`), JSON.stringify(result.violations, null, 2));
  }

  async shot(name: string) {
    await this.testInfo.attach(name, { body: await this.page.screenshot({ animations: "disabled" }), contentType: "image/png" });
  }

  /** Compare with the known list. Call once at the end of each test. */
  done() {
    const prefix = `${this.testInfo.project.name} | ${this.scenario}`;
    const found = Object.fromEntries(Object.entries(this.items).map(([k, v]) => [k, v]));
    const mode = process.env.E2E_KNOWN;
    const known = readKnown();
    const mine = Object.fromEntries(Object.entries(known).filter(([key]) => key.startsWith(prefix + " | ")));
    if (mode === "write") {
      for (const key of Object.keys(mine)) delete known[key];
      for (const [kind, where] of Object.entries(found)) known[`${prefix} | ${kind}`] = where.size;
      writeKnown(known);
      return;
    }
    const added = Object.entries(found)
      .filter(([kind, where]) => where.size > (mine[`${prefix} | ${kind}`] ?? 0))
      .map(([kind, where]) => `${prefix} | ${kind}: ${where.size} (known ${mine[`${prefix} | ${kind}`] ?? 0}) ${[...where].slice(0, 4).join(", ")}`);
    const fixed = Object.entries(mine).filter(([key, n]) => (found[key.slice(prefix.length + 3)]?.size ?? 0) < n);
    if (mode === "prune" && fixed.length) {
      for (const [key] of fixed) {
        const now = found[key.slice(prefix.length + 3)]?.size ?? 0;
        if (now) known[key] = now; else delete known[key];
      }
      writeKnown(known);
    }
    expect(added, "new findings; fix them (DESIGN.md 1, 8, 9)").toEqual([]);
    if (mode !== "prune") expect(fixed.map(([key]) => key), "fixed findings are still listed; run with E2E_KNOWN=prune").toEqual([]);
  }
}

export async function openApp(page: Page) {
  const ui = process.env.CC_E2E_UI;
  if (!ui) throw new Error("CC_E2E_UI is not set; run through playwright.config.ts");
  await page.goto(ui);
  // The title bar's Notifications button is there at every window size; on a phone
  // Settings lives in the navigation menu, not on screen.
  await expect(page.getByRole("button", { name: "Notifications" })).toBeAttached();
}

export const messageBox = (page: Page) => page.getByRole("textbox", { name: /^(Message|New task)$/ });

/**
 * Clicks the way a person would. If another surface covers the control (a finding
 * already noted by inView), first hide the work pane, which is what a person would
 * do to reach it.
 */
export async function press(page: Page, f: Findings, locator: Locator, what: string) {
  if (!(await f.inView(locator, what))) {
    const hide = page.getByRole("button", { name: "Hide workspace" });
    if (await hide.isVisible()) await hide.click();
    await locator.scrollIntoViewIfNeeded();
  }
  await locator.click();
}

/** Opens a new section and starts a task in the given mode. */
export async function startTask(page: Page, f: Findings, mode: "Ask" | "Plan" | "Build", prompt: string) {
  // Open the app once per test; reloading mid-test is not what a person does.
  if (!page.url().startsWith("http")) await openApp(page);
  await page.getByRole("button", { name: "Create new section" }).first().click();
  const box = page.getByRole("textbox", { name: "New task" });
  await expect(box).toBeVisible();
  await page.getByRole("combobox", { name: "Execution mode" }).selectOption({ label: mode });
  const started = page.getByRole("textbox", { name: "Message" });
  for (let attempt = 1; attempt <= 2; attempt++) {
    await box.fill(prompt);
    await page.waitForTimeout(300);
    if ((await box.inputValue()) !== prompt) {
      // App issue seen intermittently: a restored draft is appended to what was typed.
      f.annotate("draft-text-changed", `expected "${prompt}", box had "${await box.inputValue()}"`);
      await box.fill(prompt);
    }
    await press(page, f, page.getByRole("button", { name: "Start task" }), "Start task");
    try {
      await expect(started).toBeAttached({ timeout: attempt === 1 ? 20_000 : 45_000 });
      return;
    } catch (error) {
      const refused = page.getByText("The server confirmed that no session was created").first();
      if (attempt === 2 || !(await refused.isVisible())) throw error;
      // App issue seen intermittently; the app itself asks the person to submit again.
      f.annotate("session-not-created", "the server confirmed no session was created; submitted again");
    }
  }
}

/**
 * Leaves no run waiting or running for the next test. A click that does not
 * finish within 5 s is recorded on the test instead of holding afterEach for
 * the whole test timeout.
 */
export async function cleanUp(page: Page, testInfo?: TestInfo) {
  for (const name of ["Deny", "Reject", "Stop current run"]) {
    const button = page.getByRole("button", { name, exact: true }).first();
    if (!(await button.isVisible().catch(() => false))) continue;
    await button.click({ force: true, timeout: 5_000 }).catch((error: unknown) => {
      testInfo?.annotations.push({ type: "cleanup-click-failed", description: `${name}: ${error instanceof Error ? error.message.split("\n")[0] : String(error)}` });
    });
  }
}
