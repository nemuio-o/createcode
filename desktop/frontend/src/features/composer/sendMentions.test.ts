import assert from "node:assert/strict";
import test from "node:test";
import { mentionAttachmentPaths } from "./sendMentions.ts";

test("mentionAttachmentPaths keeps known, attachable divides in mention order", () => {
  const known = ["src/App.tsx", "README.md", "src/logo.png", "docs/report.pdf"];
  const prompt = "compare @README.md with @src/App.tsx and @src/logo.png";
  assert.deepEqual(mentionAttachmentPaths(prompt, known), ["README.md", "src/App.tsx"]);
});

test("mentionAttachmentPaths drops unknown paths and non-file mentions", () => {
  const known = ["src/App.tsx"];
  assert.deepEqual(mentionAttachmentPaths("see @missing.tsx and @team", known), []);
});

test("mentionAttachmentPaths caps the number attached", () => {
  const known = ["a.ts", "b.ts", "c.ts", "d.ts"];
  assert.deepEqual(mentionAttachmentPaths("@a.ts @b.ts @c.ts @d.ts", known, 2), ["a.ts", "b.ts"]);
});

test("mentionAttachmentPaths returns nothing without a known file list", () => {
  assert.deepEqual(mentionAttachmentPaths("@a.ts", []), []);
});
