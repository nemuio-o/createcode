import assert from "node:assert/strict";
import test from "node:test";
import {
  isOpinionSelectionValid,
  matchesOpinionFilter,
  normalizeOpinionItems,
  OPINION_MODEL_LIMIT,
  OPINION_SYSTEM,
  opinionQuestion,
  opinionRequestBody,
  precedingUserRequest,
  selectableOpinionModels,
  splitOpinionModels,
  toggleOpinionModel,
} from "./opinion.ts";

test("opinionQuestion joins the request and the reply", () => {
  assert.equal(
    opinionQuestion("How do I sort?", "Use Array.sort with a comparator."),
    "The user asked:\nHow do I sort?\n\nThe assistant answered:\nUse Array.sort with a comparator.",
  );
});

test("opinionQuestion drops blank sections", () => {
  assert.equal(opinionQuestion("", "just the answer"), "The assistant answered:\njust the answer");
  assert.equal(opinionQuestion("only the question", "   "), "The user asked:\nonly the question");
  assert.equal(opinionQuestion("  ", "  "), "");
});

test("opinionRequestBody carries the question, models and system prompt", () => {
  assert.deepEqual(opinionRequestBody("Q", ["m1", "m2"]), { prompt: "Q", models: ["m1", "m2"], system: OPINION_SYSTEM });
});

test("opinionRequestBody copies the model array", () => {
  const models = ["m1"];
  const body = opinionRequestBody("Q", models);
  body.models.push("m2");
  assert.deepEqual(models, ["m1"]);
});

test("selectableOpinionModels hides the session's current model", () => {
  const models = [
    { id: "a", name: "A", group: "g" },
    { id: "b", name: "B", group: "g" },
  ];
  assert.deepEqual(selectableOpinionModels(models, "a").map((model) => model.id), ["b"]);
  assert.deepEqual(selectableOpinionModels(models, "z").map((model) => model.id), ["a", "b"]);
});

const filterModels = [
  { id: "a", name: "Alpha", group: "OpenAI" },
  { id: "b", name: "Beta", group: "Anthropic" },
  { id: "c", name: "Gamma", group: "OpenAI" },
];

test("matchesOpinionFilter matches the name and provider, case-insensitively", () => {
  assert.equal(matchesOpinionFilter(filterModels[0], "alph"), true);
  assert.equal(matchesOpinionFilter(filterModels[0], "ALPHA"), true);
  assert.equal(matchesOpinionFilter(filterModels[1], "anthropic"), true);
  assert.equal(matchesOpinionFilter(filterModels[1], "openai"), false);
  assert.equal(matchesOpinionFilter(filterModels[0], "   "), true);
  assert.equal(matchesOpinionFilter(filterModels[0], ""), true);
});

test("splitOpinionModels filters by provider and keeps matching order", () => {
  assert.deepEqual(splitOpinionModels(filterModels, [], "openai").matches.map((model) => model.id), ["a", "c"]);
  assert.deepEqual(splitOpinionModels(filterModels, [], " bet ").matches.map((model) => model.id), ["b"]);
  assert.deepEqual(splitOpinionModels(filterModels, [], "zzz"), { pinned: [], matches: [] }, "drives the empty state");
});

test("splitOpinionModels pins the selected models above the matches", () => {
  const split = splitOpinionModels(filterModels, ["a"], "gamma");
  assert.deepEqual(split.pinned.map((model) => model.id), ["a"], "selected stays visible when filtered out");
  assert.deepEqual(split.matches.map((model) => model.id), ["c"]);
});

test("splitOpinionModels keeps the original order when no filter is set", () => {
  const split = splitOpinionModels(filterModels, ["b"], "");
  assert.deepEqual(split.pinned, [], "nothing is reordered under the pointer");
  assert.deepEqual(split.matches.map((model) => model.id), ["a", "b", "c"]);
  assert.notEqual(split.matches, filterModels, "returns a new array");
});

test("isOpinionSelectionValid accepts one to three models", () => {
  assert.equal(isOpinionSelectionValid([]), false);
  assert.equal(isOpinionSelectionValid(["a"]), true);
  assert.equal(isOpinionSelectionValid(["a", "b", "c"]), true);
  assert.equal(isOpinionSelectionValid(["a", "b", "c", "d"]), false);
  assert.equal(OPINION_MODEL_LIMIT, 3);
});

test("toggleOpinionModel adds, removes and respects the limit", () => {
  assert.deepEqual(toggleOpinionModel([], "a"), ["a"]);
  assert.deepEqual(toggleOpinionModel(["a", "b"], "a"), ["b"]);
  assert.deepEqual(toggleOpinionModel(["a", "b", "c"], "d"), ["a", "b", "c"]);
});

test("precedingUserRequest finds the closest earlier request with text", () => {
  const messages = [
    { Seq: 0, Message: { role: "user", content: "first" } },
    { Seq: 1, Message: { role: "assistant", content: "answer one" } },
    { Seq: 2, Message: { role: "user", content: "second" } },
    { Seq: 3, Message: { role: "tool", content: "result" } },
    { Seq: 4, Message: { role: "assistant", content: "answer two" } },
  ];
  assert.equal(precedingUserRequest(messages, 4), "second");
  assert.equal(precedingUserRequest(messages, 1), "first");
  assert.equal(precedingUserRequest(messages, 0), "");
  assert.equal(precedingUserRequest([], 3), "");
});

test("normalizeOpinionItems coerces missing fields to empty strings", () => {
  const items = normalizeOpinionItems([
    { model: "m1", content: "hi" },
    { model: "m2", error: "timeout" },
  ]);
  assert.deepEqual(items, [
    { model: "m1", content: "hi", error: "" },
    { model: "m2", content: "", error: "timeout" },
  ]);
  assert.deepEqual(normalizeOpinionItems(null), []);
});
