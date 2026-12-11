import assert from "node:assert/strict";
import test from "node:test";
import {
  rewindFileWord,
  rewindPreviewModel,
  rewindRequest,
  rewindSummary,
  type RewindPreview,
} from "./rewindPreview.ts";

const preview = (overrides: Partial<RewindPreview> = {}): RewindPreview => ({
  removed_messages: 0,
  files_skipped: false,
  files_restored: 0,
  files_deleted: 0,
  changed_files: null,
  conversation_only: false,
  dry_run: true,
  ...overrides,
});

test("rewindRequest produces the preview, messages-only and messages-and-files bodies", () => {
  assert.deepEqual(rewindRequest(7, "preview"), { message: 7, dryRun: true, mode: "both" });
  assert.deepEqual(rewindRequest(7, "messages-only"), { message: 7, mode: "conversation" });
  assert.deepEqual(rewindRequest(7, "messages-and-files"), { message: 7, mode: "both" });
});

test("rewindPreviewModel reports removed messages, changed files and the messages-only flag", () => {
  const model = rewindPreviewModel(preview({
    removed_messages: 4,
    files_restored: 2,
    files_deleted: 1,
    changed_files: [
      { path: "src/a.ts", action: "modified" },
      { path: "src/b.ts", action: "deleted" },
      { path: "src/c.ts", action: "restored" },
    ],
  }));
  assert.equal(model.removedMessages, 4);
  assert.equal(model.messagesOnly, false);
  assert.deepEqual(model.files.map((file) => file.path), ["src/a.ts", "src/b.ts", "src/c.ts"]);
  assert.equal(model.nothingToDo, false);
});

test("rewindPreviewModel handles files skipped and empty previews", () => {
  const only = rewindPreviewModel(preview({ removed_messages: 2, files_skipped: true, conversation_only: true }));
  assert.equal(only.messagesOnly, true);
  assert.equal(only.nothingToDo, false);
  const empty = rewindPreviewModel(preview());
  assert.equal(empty.nothingToDo, true);
  assert.deepEqual(rewindPreviewModel(null).files, []);
});

test("changed_files entries without a path are ignored", () => {
  const model = rewindPreviewModel(preview({
    changed_files: [{ path: "", action: "modified" }, { path: "keep.ts", action: "modified" }],
  }));
  assert.deepEqual(model.files.map((file) => file.path), ["keep.ts"]);
});

test("rewindFileWord maps the server's actions", () => {
  assert.equal(rewindFileWord("deleted"), "deleted");
  assert.equal(rewindFileWord("restored"), "restored");
  assert.equal(rewindFileWord("modified"), "modified");
  assert.equal(rewindFileWord("weird"), "modified");
});

test("rewindSummary explains files restored and deleted after the real call", () => {
  assert.match(rewindSummary({ ...preview({ removed_messages: 3, files_restored: 2, files_deleted: 1, dry_run: false }) }), /3 message\(s\) removed, 2 file/);
  assert.match(rewindSummary({ ...preview({ removed_messages: 3, conversation_only: true }) }), /files were not changed/);
  assert.equal(rewindSummary(null), "");
});
