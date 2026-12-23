import assert from "node:assert/strict";
import test from "node:test";
import { renderToStaticMarkup } from "react-dom/server";
import { Bars, Blocks, Dials, DiffSquares, Diverge, DotStrip, Heatmap, SplitBar, TimeBands } from "./charts";

const now = Date.UTC(2026, 11, 8, 12);

test("a split bar writes every count, including zero, and draws no part for a zero", () => {
  const markup = renderToStaticMarkup(<SplitBar label="Results" parts={[{ key: "d", label: "Done", value: 3, tone: "done" }, { key: "f", label: "Failed", value: 0, tone: "failed" }]} />);
  assert.match(markup, /aria-label="Results"/);
  assert.match(markup, /Done<\/span> <b>3<\/b>/);
  assert.match(markup, /Failed<\/span> <b>0<\/b>/);
  assert.equal((markup.match(/data-tone="failed"/g) || []).length, 1, "the zero part is only written");
});

test("behind and ahead are drawn on their own sides, and an unknown one is marked", () => {
  const markup = renderToStaticMarkup(<><Diverge behind={4} ahead={0} max={4} /><Diverge behind={null} ahead={null} max={4} /></>);
  assert.match(markup, /data-side="behind" style="width:100%"/);
  assert.match(markup, /data-side="ahead" style="width:0%"/);
  assert.equal((markup.match(/data-unknown/g) || []).length, 1);
});

test("blocks are one per to-do, and one bar for very many", () => {
  assert.equal((renderToStaticMarkup(<Blocks done={2} overdue={1} total={5} />).match(/<i/g) || []).length, 5);
  assert.equal((renderToStaticMarkup(<Blocks done={10} overdue={2} total={30} />).match(/<i/g) || []).length, 3);
});

test("a dial with no known limit is drawn as unknown, not as empty; past the limit it stays full", () => {
  const dial = { label: "A", value: "1:00", tone: "needs" as const, spoken: "waited 1:00" };
  const markup = renderToStaticMarkup(<Dials label="Waits" dials={[{ ...dial, key: "a" }, { ...dial, key: "b", fraction: 1.8 }]} />);
  assert.match(markup, /data-unknown="true"/);
  assert.equal((markup.match(/nh-dial-arc/g) || []).length, 1);
  assert.match(markup, /stroke-dasharray="100 100"/);
});

test("bars leave one gap where nothing was recorded, and say a real zero", () => {
  const markup = renderToStaticMarkup(<Bars now label="Tokens" missingLabel="Not recorded" columns={[{ label: "12/01", missing: true, values: [0] }, { label: "12/02", missing: true, values: [0] }, { label: "12/03", values: [0], spoken: "0 tokens" }, { label: "12/04", values: [10], spoken: "10 tokens" }]} />);
  assert.equal((markup.match(/class="nh-bar-missing"/g) || []).length, 1, "neighbouring days share one gap");
  assert.match(markup, /12\/03: 0 tokens/);
  assert.match(markup, /data-now="true"/);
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
