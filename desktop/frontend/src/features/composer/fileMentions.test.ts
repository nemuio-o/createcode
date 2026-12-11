import assert from "node:assert/strict";
import test from "node:test";
import {
  fileDisplayName,
  fileMentionsInPrompt,
  findMention,
  fuzzyScore,
  insertMention,
  rankFiles,
} from "./fileMentions.ts";

test("findMention detects an @ token at the caret", () => {
  assert.deepEqual(findMention("look at @src/ma", 14), { query: "src/m", start: 8, end: 15 });
  assert.deepEqual(findMention("@app", 4), { query: "app", start: 0, end: 4 });
  assert.deepEqual(findMention("mail me@host", 12), null, "an email is not a mention");
});

test("findMention extends over the rest of the token so the whole mention is replaced", () => {
  const value = "open @src/main.go now";
  assert.equal(value.indexOf(" now"), 17);
  assert.deepEqual(findMention(value, 10), { query: "src/", start: 5, end: 17 });
});

test("findMention wants nothing for a plain word", () => {
  assert.equal(findMention("hello world", 11), null);
  assert.deepEqual(findMention("@done and more", 5), { query: "done", start: 0, end: 5 });
});

test("findMention allows an empty query right after the @", () => {
  assert.deepEqual(findMention("say @", 5), { query: "", start: 4, end: 5 });
  assert.deepEqual(findMention("text @", 6), { query: "", start: 5, end: 6 });
});

test("fuzzyScore is case-insensitive and prefers contiguous path matches", () => {
  assert.ok(fuzzyScore("src/App.tsx", "app") > 0);
  assert.ok(fuzzyScore("src/App.tsx", "APP") > 0);
  assert.equal(fuzzyScore("src/App.tsx", "xyz"), -1);
  assert.ok(fuzzyScore("src/App.tsx", "app") > fuzzyScore("src/some/other/appendix.ts", "app"));
});

test("rankFiles filters non-matches, caps the list and orders by score", () => {
  const files = ["src/App.tsx", "src/app.css", "README.md", "docs/app-guide.md"];
  const ranked = rankFiles(files, "app");
  assert.equal(ranked.includes("README.md"), false);
  assert.equal(ranked.length, 3);
  assert.equal(rankFiles(files, "", 2).length, 2);
});

test("insertMention replaces the whole token and leaves a trailing space", () => {
  const trigger = { query: "sr", start: 5, end: 8 };
  assert.deepEqual(insertMention("open @sr rest", trigger, "src/App.tsx"), {
    value: "open @src/App.tsx  rest",
    caret: 18,
  });
});

test("fileMentionsInPrompt keeps file paths and drops plain words and duplicates", () => {
  const prompt = "see @src/App.tsx and @README.md. also @team and @src/App.tsx again";
  assert.deepEqual(fileMentionsInPrompt(prompt), ["src/App.tsx", "README.md"]);
});

test("fileDisplayName returns the last path segment", () => {
  assert.equal(fileDisplayName("src/features/composer/quote.ts"), "quote.ts");
  assert.equal(fileDisplayName("README.md"), "README.md");
});
