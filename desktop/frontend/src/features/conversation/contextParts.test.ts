import assert from "node:assert/strict";
import test from "node:test";
import {
  contextKindLabelKey,
  CONTEXT_KIND_ORDER,
  groupContextParts,
  normalizeContext,
  sumTokens,
  type ContextPart,
} from "./contextParts.ts";

const part = (kind: ContextPart["kind"], name: string, tokens: number, text = ""): ContextPart => ({ kind, name, tokens, text });

test("groupContextParts orders kinds by the display order", () => {
  const groups = groupContextParts([
    part("attachment", "a.txt", 3),
    part("system", "System", 100),
    part("rules", "AGENTS.md", 20),
  ]);
  assert.deepEqual(groups.map((group) => group.kind), ["system", "rules", "attachment"]);
});

test("groupContextParts keeps each kind's parts in input order and sums tokens", () => {
  const groups = groupContextParts([
    part("memory", "one", 5),
    part("memory", "two", 7),
    part("system", "System", 10),
  ]);
  const memory = groups.find((group) => group.kind === "memory")!;
  assert.deepEqual(memory.parts.map((item) => item.name), ["one", "two"]);
  assert.equal(memory.tokens, 12);
});

test("groupContextParts sends unknown kinds to the end", () => {
  const groups = groupContextParts([
    part("mystery" as ContextPart["kind"], "x", 1),
    part("system", "System", 2),
  ]);
  assert.deepEqual(groups.map((group) => group.kind), ["system", "other"]);
});

test("groupContextParts skips empty input", () => {
  assert.deepEqual(groupContextParts([]), []);
});

test("sumTokens ignores non-finite counts", () => {
  const parts = [part("system", "a", 4), { kind: "rules", name: "b", text: "", tokens: Number.NaN } as ContextPart];
  assert.equal(sumTokens(parts), 4);
});

test("contextKindLabelKey recognizes known kinds and reports others", () => {
  assert.equal(contextKindLabelKey("tools"), "tools");
  assert.equal(contextKindLabelKey("nope"), "other");
  assert.deepEqual([...CONTEXT_KIND_ORDER], ["system", "rules", "memory", "skill", "agent", "tools", "attachment"]);
});

test("normalizeContext fills a safe shape and sums tokens when the total is missing", () => {
  const value = normalizeContext({
    sessionID: "ses_1",
    messageCount: 4,
    parts: [part("system", "System", 30), part("rules", "r", 12)],
  });
  assert.equal(value.sessionID, "ses_1");
  assert.equal(value.messageCount, 4);
  assert.equal(value.totalTokens, 42);
});

test("normalizeContext tolerates missing fields", () => {
  const value = normalizeContext(null);
  assert.deepEqual(value, { sessionID: "", messageCount: 0, totalTokens: 0, parts: [] });
});

test("tokenCountLabel uses one translated unit and the singular for one", async () => {
  const { tokenCountLabel } = await import("./contextParts.ts");
  const en = (english: string) => english;
  const ja = (_english: string, japanese: string) => japanese;
  assert.equal(tokenCountLabel(1, en), "1 token");
  assert.equal(tokenCountLabel(1234, en), `${(1234).toLocaleString()} tokens`);
  assert.equal(tokenCountLabel(5, ja), "5 トークン");
});

test("contextSummaryLabel keeps the instruction total apart from the uncounted history", async () => {
  const { contextSummaryLabel } = await import("./contextParts.ts");
  const en = (english: string) => english;
  const ja = (_english: string, japanese: string) => japanese;
  assert.equal(contextSummaryLabel({ messageCount: 2, totalTokens: 233 }, en), "Instructions: 233 tokens · History: 2 messages (tokens unavailable)");
  assert.equal(contextSummaryLabel({ messageCount: 1, totalTokens: 1 }, en), "Instructions: 1 token · History: 1 message (tokens unavailable)");
  assert.equal(contextSummaryLabel({ messageCount: 2, totalTokens: 233 }, ja), "指示：233 トークン · 履歴：2 件（トークン数は取得できません）");
});
