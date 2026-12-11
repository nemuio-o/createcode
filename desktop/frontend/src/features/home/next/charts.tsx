// Shared chart parts for Home widgets (docs/archive/createcode-home-chart-views-plan-2026-12.md section 2).
// Colours come from the state tokens through data-tone; every value is also given as text,
// shapes tell states apart without colour, and an unknown value is never drawn as zero.

export type Tone = "done" | "failed" | "running" | "needs" | "stopped" | "unknown" | "accent" | "added" | "deleted";

const pct = (value: number, max: number) => `${Math.max(0, Math.min(100, (value / Math.max(max, 1)) * 100))}%`;

/** Vertical bars. A column with several segments is stacked; tones[i] colours segment i. */
export function Bars({ columns, label, tones, names, compact, missingLabel }: {
  /** `short` is the text under the bar when it differs from the spoken label ("" hides it).
   * `missing` marks a column with no data: no bar is drawn (never a zero bar); neighbours share one `missingLabel` gap. */
  columns: { label: string; values: number[]; short?: string; missing?: boolean }[];
  label: string;
  tones?: Tone[];
  /** Spoken name of each segment, e.g. ["done", "failed"]. */
  names?: string[];
  /** No labels under the bars (small tiles). */
  compact?: boolean;
  /** Text shown in place of missing columns, e.g. "Not recorded". */
  missingLabel?: string;
}) {
  const max = Math.max(1, ...columns.filter((column) => !column.missing).map((column) => column.values.reduce((sum, value) => sum + value, 0)));
  // Runs of missing columns become one gap as wide as the columns it stands for.
  const groups: { start: number; count: number }[] = [];
  columns.forEach((column, index) => {
    const last = groups.at(-1);
    if (column.missing && last && columns[last.start].missing && last.start + last.count === index) last.count += 1;
    else groups.push({ start: index, count: 1 });
  });
  return <figure className="nh-bars" data-compact={compact || undefined} aria-label={label}>
    <ol>{groups.map(({ start, count }) => {
      const column = columns[start];
      const index = start;
      if (column.missing) {
        const span = columns.slice(start, start + count);
        const text = missingLabel ?? "—";
        const days = count > 1 ? `${span[0].label} – ${span[count - 1].label}` : column.label;
        return <li key={index} className="nh-bar-missing" style={{ flexGrow: count }}>
          <span className="nh-bar-gap" aria-hidden="true"><span>{text}</span></span>
          {!compact && <small aria-hidden="true">{span[0].short ?? span[0].label}</small>}
          <span className="sr-only">{`${days}: ${text}`}</span>
        </li>;
      }
      const spoken = column.values.length > 1 && names ? column.values.map((value, segment) => `${names[segment] ?? ""} ${value}`).join(", ") : String(column.values.reduce((sum, value) => sum + value, 0));
      return <li key={index}>
        <span className="nh-bar-stack" style={{ height: pct(column.values.reduce((sum, value) => sum + value, 0), max) }}>
          {column.values.map((value, segment) => value > 0 && <span key={segment} className="nh-bar" data-tone={tones?.[segment] ?? "accent"} style={{ flexGrow: value }} />)}
        </span>
        {!compact && <small aria-hidden="true">{column.short ?? column.label}</small>}
        <span className="sr-only">{`${column.label}: ${spoken}`}</span>
      </li>;
    })}</ol>
  </figure>;
}

export type HBarRow = {
  key: string;
  label: string;
  /** Text shown at the right, e.g. "2 h 5 min" or "+12 −3". */
  display: string;
  /** Segments laid end to end; an empty list means unknown and draws no bar. */
  segments: { value: number; tone: Tone }[];
  sub?: string;
  onClick?: () => void;
};

/** Horizontal bars with optional tick lines. `scale` maps a value to 0..1 (default linear against max). */
export function HBars({ rows, label, max, ticks, scale }: {
  rows: HBarRow[];
  label: string;
  max?: number;
  ticks?: { at: number; label: string }[];
  scale?: (value: number) => number;
}) {
  const top = max ?? Math.max(1, ...rows.map((row) => row.segments.reduce((sum, segment) => sum + segment.value, 0)));
  const place = (value: number) => scale ? `${Math.max(0, Math.min(1, scale(value))) * 100}%` : pct(value, top);
  return <figure className="nh-hbars" aria-label={label}>
    {ticks && ticks.length > 0 && <div className="nh-hbar-ticks" aria-hidden="true">
      <div>{ticks.map((tick) => <span key={tick.label} style={{ left: place(tick.at) }}>{tick.label}</span>)}</div>
    </div>}
    <ul>{rows.map((row) => {
      const total = row.segments.reduce((sum, segment) => sum + segment.value, 0);
      const body = <>
        <span className="nh-hbar-name"><strong>{row.label}</strong>{row.sub && <small>{row.sub}</small>}</span>
        <span className="nh-hbar-track" aria-hidden="true">
          {ticks?.map((tick) => <i key={tick.label} style={{ left: place(tick.at) }} />)}
          {row.segments.length > 0
            ? <span className="nh-hbar-fill" style={{ width: place(total) }}>{row.segments.map((segment, index) => segment.value > 0 && <span key={index} data-tone={segment.tone} style={{ flexGrow: segment.value }} />)}</span>
            : <span className="nh-hbar-unknown" />}
        </span>
        <span className="nh-hbar-value">{row.display}</span>
      </>;
      return <li key={row.key}>{row.onClick ? <button type="button" className="nh-hbar" onClick={row.onClick}>{body}</button> : <div className="nh-hbar">{body}</div>}</li>;
    })}</ul>
  </figure>;
}

/** A row of state dots, oldest first. Failed is a cross, running a half circle, unknown a hollow ring. */
export function DotStrip({ dots, label }: { dots: { key: string; tone: Tone; label: string }[]; label: string }) {
  return <ol className="nh-dots" aria-label={label}>
    {dots.map((dot) => <li key={dot.key} data-tone={dot.tone} title={dot.label}><span className="sr-only">{dot.label}</span></li>)}
  </ol>;
}

/** One proportion band with its counts written underneath. Parts with no items are left out. */
export function ShareBar({ parts, label, legend = true }: { parts: { key: string; label: string; value: number; tone: Tone }[]; label: string; legend?: boolean }) {
  const shown = parts.filter((part) => part.value > 0);
  const total = shown.reduce((sum, part) => sum + part.value, 0);
  return <figure className="nh-share" aria-label={label}>
    <span className="nh-share-band" aria-hidden="true">
      {total > 0 ? shown.map((part) => <span key={part.key} data-tone={part.tone} style={{ flexGrow: part.value }} />) : <span data-tone="unknown" style={{ flexGrow: 1 }} />}
    </span>
    {legend
      ? <figcaption>{parts.map((part) => <span key={part.key} data-tone={part.tone} title={`${part.label} ${part.value}`}><i aria-hidden="true" /><span className="nh-share-name">{part.label}</span> {part.value}</span>)}</figcaption>
      : <figcaption className="sr-only">{parts.map((part) => `${part.label} ${part.value}`).join(", ")}</figcaption>}
  </figure>;
}

/** `quiet` is when a running band last changed; from there to its end it is drawn hatched. */
export type TimeBand = { key: string; start: number; end: number; tone: Tone; label: string; stuck?: boolean; quiet?: number };
export type TimeBandRow = { key: string; label: string; bands: TimeBand[]; spoken: string; note?: string };

/**
 * Rows of runs on one time axis from `from` to `to`, with a line at `now`.
 * Every band carries a title; each row has one spoken sentence. A stuck run gets an end mark, not only a colour.
 */
export function TimeBands({ rows, from, to, now, ticks, label, nowLabel }: {
  rows: TimeBandRow[];
  from: number;
  to: number;
  now: number;
  ticks: { at: number; label: string }[];
  label: string;
  /** Text above the now line, e.g. "now". */
  nowLabel: string;
}) {
  const span = Math.max(1, to - from);
  const at = (time: number) => Math.max(0, Math.min(1, (time - from) / span)) * 100;
  return <figure className="nh-timebands" aria-label={label}><div className="nh-timebands-grid">
    <div className="nh-timeband-ticks" aria-hidden="true">
      {ticks.map((tick) => <span key={tick.label} style={{ left: `${at(tick.at)}%` }}>{tick.label}</span>)}
      <span className="nh-timeband-now-label" style={{ left: `${at(now)}%` }}>{nowLabel}</span>
    </div>
    <ul>{rows.map((row) => <li key={row.key}>
      <span className="nh-timeband-name" aria-hidden="true" title={row.label}>{row.label}</span>
      <span className="nh-timeband-track">
        {ticks.map((tick) => <i key={tick.label} aria-hidden="true" style={{ left: `${at(tick.at)}%` }} />)}
        {/* Under the bands, so a stuck mark at now stays visible. */}
        <b className="nh-timeband-now" aria-hidden="true" style={{ left: `${at(now)}%` }} />
        {row.bands.map((band) => <span key={band.key} className="nh-timeband" data-tone={band.tone} data-stuck={band.stuck || undefined} title={band.label}
          style={{ left: `${at(band.start)}%`, width: `${Math.max(0, at(band.end) - at(band.start))}%` }}>
          {band.quiet !== undefined && band.end > band.start && band.quiet < band.end && <span className="nh-timeband-quiet" style={{ width: `${Math.min(100, ((band.end - Math.max(band.quiet, band.start)) / (band.end - band.start)) * 100)}%` }} />}
        </span>)}
      </span>
      <span className="nh-timeband-note" aria-hidden="true">{row.note && <span className="nh-flag">{row.note}</span>}</span>
      <span className="sr-only">{row.spoken}</span>
    </li>)}</ul>
  </div></figure>;
}
