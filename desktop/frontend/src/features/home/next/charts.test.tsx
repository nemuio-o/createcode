import assert from "node:assert/strict";
import test from "node:test";
import { renderToStaticMarkup } from "react-dom/server";
import { AreaChart, Dials, DiffSquares, DotStrip, Heatmap, Ring, TimeBands } from "./charts";

const now = Date.UTC(2026, 11, 8, 12);

test("ring writes every count, including zero, and draws no arc for a zero part", () => {
  const markup = renderToStaticMarkup(<Ring label="Results" center="75%" parts={[{ key: "d", label: "Done", value: 3, tone: "done" }, { key: "s", label: "Stopped", value: 1, tone: "stopped" }, { key: "f", label: "Failed", value: 0, tone: "failed" }]} />);
  assert.match(markup, /aria-label="Results"/);
  assert.match(markup, /Done<\/span> <b>3<\/b>/);
  assert.match(markup, /Failed<\/span> <b>0<\/b>/);
  assert.equal((markup.match(/data-tone="failed"/g) || []).length, 1, "the zero part is only in the legend");
  assert.match(markup, /stroke-dasharray="73 27"/, "three quarters, less the gap between parts");
});

test("a ring's further names share the last part's arc and are still written", () => {
  const markup = renderToStaticMarkup(<Ring label="Models" parts={[{ key: "a", label: "A", value: 6, tone: "series-1" }, { key: "other", label: "Other", value: 4, tone: "series-rest" }]} rest={[{ key: "b", label: "B", value: 3, tone: "series-rest" }, { key: "c", label: "C", value: 1, tone: "series-rest" }]} />);
  assert.equal((markup.match(/nh-ring-arc/g) || []).length, 2);
  assert.match(markup, />B<\/span> <b>3<\/b>/);
  assert.doesNotMatch(markup, />Other<\/span>/);
});

test("a dial with no known limit is drawn as unknown, not as empty; past the limit it stays full", () => {
  const dial = { label: "A", value: "1:00", tone: "needs" as const, spoken: "waited 1:00" };
  const markup = renderToStaticMarkup(<Dials label="Waits" dials={[{ ...dial, key: "a" }, { ...dial, key: "b", fraction: 1.8 }]} />);
  assert.match(markup, /data-unknown="true"/);
  assert.equal((markup.match(/nh-ring-arc/g) || []).length, 1);
  assert.match(markup, /stroke-dasharray="100 100"/);
});

test("the area chart leaves a gap where nothing was recorded, and draws a real zero", () => {
  const markup = renderToStaticMarkup(<AreaChart label="Tokens" missingLabel="Not recorded" topLabel={String} points={[{ label: "12/01" }, { label: "12/02" }, { label: "12/03 0 tokens", value: 0 }, { label: "12/04 10 tokens", value: 10 }]} />);
  assert.equal((markup.match(/class="nh-area-gap"/g) || []).length, 1, "neighbouring days share one gap");
  assert.match(markup, /points="62.50,100.00 87.50,0.00"/, "the line starts at the first recorded day");
  assert.match(markup, /12\/01: Not recorded/);
});

test("heatmap cells that were not loaded are not counted as zero", () => {
  const markup = renderToStaticMarkup(<Heatmap label="Runs" less="0" more={(max) => `${max} an hour`} ticks={[]} rows={[{ key: "d", label: "Today", total: "4", cells: [{ label: "0:00" }, { label: "1:00", value: 0 }, { label: "2:00", value: 4 }] }]} />);
  assert.match(markup, /data-level="none" title="0:00"/);
  assert.match(markup, /data-level="0" title="1:00"/);
  assert.match(markup, /data-level="4" title="2:00"/);
  assert.match(markup, /Today: 4/);
});

test("diff squares keep one square for a side that has any lines", () => {
  const tones = (added?: number, deleted?: number) => (renderToStaticMarkup(<DiffSquares added={added} deleted={deleted} />).match(/data-tone="(\w+)"/g) || []).map((tone) => tone.slice(11, -1)[0]).join("");
  assert.equal(tones(500, 1), "aaaad");
  assert.equal(tones(1, 500), "adddd");
  assert.equal(tones(10, 0), "aaaaa");
  assert.equal(tones(undefined, undefined), "");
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
