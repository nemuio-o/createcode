import { strict as assert } from "node:assert";
import { mergeText } from "./merge.ts";
assert.deepEqual(mergeText("a\nb\nc", "A\nb\nc", "a\nb\nC"), {
  text: "A\nb\nC",
  conflicts: [],
});
assert.deepEqual(mergeText("a\nb", "new\na\nb", "a\nB"), {
  text: "new\na\nB",
  conflicts: [],
});
assert.deepEqual(mergeText("a\nb", "a\nB", "a\nB"), {
  text: "a\nB",
  conflicts: [],
});
const conflict = mergeText("a\nb\nc", "a\nlocal\nc", "a\nremote\nc");
assert.equal(conflict.conflicts.length, 1);
assert.equal(conflict.conflicts[0].base, "b");
assert.equal(conflict.conflicts[0].local, "local");
assert.equal(conflict.conflicts[0].server, "remote");
assert.ok(conflict.text.startsWith("a\n"));
assert.ok(conflict.text.endsWith("\nc"));
assert.equal(
  mergeText("a\nb\nc\nd", "a\nB\nc\nD", "A\nb\nc\nd").text,
  "A\nB\nc\nD",
);
assert.equal(mergeText("", "local", "remote").conflicts.length, 1);
assert.equal(mergeText("a\nb\n", "a\nB\n", "A\nb\n").text, "A\nB\n");
for (let first = 0; first < 20; first++) {
  for (let second = 0; second < 20; second++) {
    if (first === second) continue;
    const base = Array.from({ length: 20 }, (_, index) => `line ${index}`);
    const local = [...base],
      remote = [...base],
      expected = [...base];
    local[first] = expected[first] = `local ${first}`;
    remote[second] = expected[second] = `server ${second}`;
    assert.deepEqual(
      mergeText(base.join("\n"), local.join("\n"), remote.join("\n")),
      { text: expected.join("\n"), conflicts: [] },
    );
  }
}
assert.deepEqual(mergeText("a\nb\nc\nd", "a\nc\nd", "a\nb\nc\nD"), {
  text: "a\nc\nD",
  conflicts: [],
});
console.log(
  "PASS: nonoverlap edits, insertions, equal edits, conflict preservation, disjoint edits, trailing newline",
);
