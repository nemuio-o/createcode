import assert from "node:assert/strict";
import test from "node:test";
import { extractTransferFiles, transferHasFiles, uniqueFiles } from "./composerDrop.ts";

const makeFile = (name: string, size = 3, type = "text/plain", lastModified = 1) => ({ name, size, type, lastModified });

test("limits extraction to file items and ignores string clipboard items", () => {
  const png = makeFile("shot.png", 42, "image/png");
  const data = {
    items: [
      { kind: "string", getAsFile: () => null },
      { kind: "file", getAsFile: () => png },
      { kind: "file", getAsFile: () => null },
    ],
  };
  assert.deepEqual(extractTransferFiles(data), [png]);
  assert.equal(transferHasFiles(data), true);
});

test("deduplicates the same file reported by files and items", () => {
  const png = makeFile("shot.png", 42, "image/png");
  const data = {
    files: [png],
    items: [{ kind: "file", getAsFile: () => png }],
  };
  assert.equal(extractTransferFiles(data).length, 1);
});

test("keeps distinct files and preserves order", () => {
  const first = makeFile("a.txt", 1);
  const second = makeFile("b.txt", 2);
  const data = { files: [first, second], items: [] };
  assert.deepEqual(extractTransferFiles(data).map((file) => file.name), ["a.txt", "b.txt"]);
});

test("ignores non-file data such as text and tab drags", () => {
  const data = { types: ["text/tab-id", "text/plain"], files: [], items: [{ kind: "string", getAsFile: () => null }] };
  assert.equal(transferHasFiles(data), false);
  assert.deepEqual(extractTransferFiles(data), []);
  assert.equal(transferHasFiles(null), false);
  assert.deepEqual(extractTransferFiles(undefined), []);
});

test("detects file transfers through types or file lists", () => {
  assert.equal(transferHasFiles({ types: ["Files"] }), true);
  assert.equal(transferHasFiles({ files: [makeFile("x.md")] }), true);
});

test("drops entries that are not file-shaped", () => {
  assert.deepEqual(uniqueFiles([null, undefined, "name", { name: 1 }, makeFile("ok.txt")]).map((file) => file.name), ["ok.txt"]);
});
