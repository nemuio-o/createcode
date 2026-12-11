import assert from "node:assert/strict";
import test from "node:test";
import { APIError } from "../../api.ts";
import { formatSearchTime, formatSearchTimeFull, matchCountLabel, searchFailureText } from "./searchFormat.ts";

const en = (english: string) => english;
const ja = (_english: string, japanese: string) => japanese;

test("matchCountLabel uses the singular for one match and keeps the + for more", () => {
  assert.equal(matchCountLabel(1, false, en), "1 match");
  assert.equal(matchCountLabel(0, false, en), "0 matches");
  assert.equal(matchCountLabel(12, false, en), "12 matches");
  assert.equal(matchCountLabel(1, true, en), "1+ matches");
  assert.equal(matchCountLabel(1, false, ja), "1件");
  assert.equal(matchCountLabel(50, true, ja), "50+件");
});

test("search times follow the app language, without seconds in the row", () => {
  const ms = Date.UTC(2026, 11, 9, 3, 5, 27);
  const row = formatSearchTime(ms, "en");
  assert.equal(row, new Date(ms).toLocaleString("en-US", { dateStyle: "medium", timeStyle: "short" }));
  assert.doesNotMatch(row, /:27/, "no seconds in the row");
  assert.equal(formatSearchTime(ms, "ja"), new Date(ms).toLocaleString("ja-JP", { dateStyle: "medium", timeStyle: "short" }));
  assert.match(formatSearchTimeFull(ms, "en"), /:27/, "the full stamp keeps the seconds");
  assert.equal(formatSearchTime(undefined, "en"), "");
  assert.equal(formatSearchTime(Number.NaN, "en"), "");
});

test("searchFailureText gives the reason and the next step for known failures", () => {
  assert.equal(searchFailureText(new APIError("too many requests", 429), en), "The server is limiting requests. Try again in a moment.");
  assert.equal(searchFailureText(new APIError("too many requests", 429), ja), "サーバーが要求を制限しています。少し待ってからやり直してください。");
  assert.match(searchFailureText(new APIError("offline", 0, undefined, false), en), /could not be reached/);
  assert.match(searchFailureText(new APIError("boom", 502), en), /could not finish the search/);
  assert.equal(searchFailureText(new Error("bad query"), en), "The search did not finish: bad query", "other failures keep the server's words");
  assert.equal(searchFailureText("", en), "The search did not finish. Try again.");
});
