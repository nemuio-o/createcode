import assert from "node:assert/strict";
import test from "node:test";
import { renderToStaticMarkup } from "react-dom/server";
import { DotStrip, HBars, ShareBar, TimeBands } from "./charts";

const now = Date.UTC(2026, 11, 8, 12);

test("share bar writes every count, including zero, and skips empty parts in the band", () => {
  const markup = renderToStaticMarkup(<ShareBar label="Results" parts={[{ key: "d", label: "Done", value: 3, tone: "done" }, { key: "f", label: "Failed", value: 0, tone: "failed" }]} />);
  assert.match(markup, /Done 3/);
  assert.match(markup, /Failed 0/);
  assert.equal((markup.match(/data-tone="failed"/g) || []).length, 1, "the zero part is only in the legend");
});

test("an unknown bar value is drawn as unknown, not as zero", () => {
  const markup = renderToStaticMarkup(<HBars label="Lines" rows={[{ key: "a", label: "a.bin", display: "—", segments: [] }]} />);
  assert.match(markup, /nh-hbar-unknown/);
  assert.doesNotMatch(markup, /nh-hbar-fill/);
});

test("dots carry a spoken label per run", () => {
  const markup = renderToStaticMarkup(<DotStrip label="CI" dots={[{ key: "1", tone: "failed", label: "CI main: Failed" }]} />);
  assert.match(markup, /aria-label="CI"/);
  assert.match(markup, /CI main: Failed/);
});

test("time bands place each run on the axis with a title, a spoken row and a now line", () => {
  const hour = 60 * 60 * 1000;
  const markup = renderToStaticMarkup(<TimeBands label="Runs" from={now - 6 * hour} to={now} now={now} nowLabel="now" ticks={[{ at: now - 3 * hour, label: "09:00" }]}
    rows={[{ key: "app", label: "app", spoken: "app: 1 done, 1 running", bands: [
      { key: "a", start: now - 6 * hour, end: now - 3 * hour, tone: "done", label: "task a: done" },
      { key: "b", start: now - 3 * hour, end: now, tone: "running", label: "task b: running" },
    ] }]} />);
  assert.match(markup, /aria-label="Runs"/);
  assert.match(markup, /title="task a: done"[^>]*left:0%;width:50%/);
  assert.match(markup, /left:50%;width:50%/);
  assert.match(markup, /class="sr-only">app: 1 done, 1 running</);
  assert.match(markup, /class="nh-timeband-now"[^>]*left:100%/);
  assert.match(markup, />09:00</);
  assert.doesNotMatch(markup, /data-stuck/);
});

test("a stuck band gets an end mark, a hatched quiet part and a note, not only a colour", () => {
  const hour = 60 * 60 * 1000;
  const markup = renderToStaticMarkup(<TimeBands label="Runs" from={now - 6 * hour} to={now} now={now} nowLabel="now" ticks={[]}
    rows={[{ key: "app", label: "app", spoken: "app: 1 running, 1 may be stuck", note: "May be stuck", bands: [
      { key: "a", start: now - 2 * hour, end: now, tone: "running", label: "task a: may be stuck", stuck: true, quiet: now - hour },
    ] }]} />);
  assert.match(markup, /data-stuck="true"/);
  assert.match(markup, /class="nh-timeband-quiet" style="width:50%"/);
  assert.match(markup, /class="nh-flag">May be stuck</);
});

test("bands outside the axis are clamped to it", () => {
  const hour = 60 * 60 * 1000;
  const markup = renderToStaticMarkup(<TimeBands label="Runs" from={now - hour} to={now} now={now} nowLabel="now" ticks={[]}
    rows={[{ key: "x", label: "x", spoken: "x", bands: [{ key: "a", start: now - 5 * hour, end: now - 0.5 * hour, tone: "failed", label: "a" }] }]} />);
  assert.match(markup, /left:0%;width:50%/);
});

test("a share legend entry keeps its count apart from the name that may shorten", () => {
  const markup = renderToStaticMarkup(<ShareBar label="Results" parts={[{ key: "d", label: "Done", value: 3, tone: "done" }]} />);
  assert.match(markup, /<span class="nh-share-name">Done<\/span> 3/);
  assert.match(markup, /title="Done 3"/);
});
