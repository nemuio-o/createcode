import assert from "node:assert/strict";
import test from "node:test";
import { countLabel, planStepWord, runHasEnded, runStatusLabel, stateWordFor, stateWordLabel } from "./stateWords.ts";

const en = (english: string) => english;
const ja = (_english: string, japanese: string) => japanese;

test("server statuses map to the seven DESIGN 7 words in both languages", () => {
  const cases: Array<[string, string, string]> = [
    ["pending", "Waiting", "待ち"],
    ["queued", "Waiting", "待ち"],
    ["running", "Running", "実行中"],
    ["failed", "Failed", "失敗"],
    ["completed", "Completed", "完了"],
    ["cancelled", "Stopped", "止めた"],
    ["interrupted_unknown", "Outcome unknown", "結果が分からない"],
  ];
  for (const [status, english, japanese] of cases) {
    assert.equal(runStatusLabel(status, en), english, status);
    assert.equal(runStatusLabel(status, ja), japanese, status);
  }
  assert.equal(stateWordLabel("needs-you", ja), "承認待ち");
});

test("an unknown status says it is unavailable instead of going blank", () => {
  assert.equal(stateWordFor("mystery"), undefined);
  assert.equal(runStatusLabel("mystery", en), "Status unavailable: mystery");
  assert.equal(runStatusLabel("", ja), "状態を取得できません: なし");
});

test("a step left in progress reads by how its run ended", () => {
  assert.equal(planStepWord("completed", "cancelled"), "completed");
  assert.equal(planStepWord("pending", "completed"), "waiting");
  assert.equal(planStepWord("in_progress", "running"), "running");
  assert.equal(planStepWord("in_progress", undefined), "running");
  assert.equal(planStepWord("in_progress", "cancelled"), "stopped");
  assert.equal(planStepWord("in_progress", "completed"), "unknown");
  assert.equal(planStepWord("in_progress", "failed"), "unknown");
  assert.equal(runHasEnded("queued"), false);
  assert.equal(runHasEnded("interrupted_unknown"), true);
});

test("counts use the singular for exactly one", () => {
  assert.equal(countLabel(1, "tool", "tools", en), "1 tool");
  assert.equal(countLabel(2, "tool", "tools", en), "2 tools");
  assert.equal(countLabel(0, "record", "records", en), "0 records");
  assert.equal(countLabel(1, "record", "records", ja), "1件");
});
