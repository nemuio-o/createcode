export type Tone = "done" | "failed" | "unclear" | "running" | "needs" | "stopped" | "unknown" | "accent" | "added" | "deleted"
  // Names without a state of their own (models, parts of a disk): a fixed, checked order of three, then grey.
  | "series-1" | "series-2" | "series-3" | "series-rest";

const pct = (value: number, max: number) => `${Math.max(0, Math.min(100, (value / Math.max(max, 1)) * 100))}%`;

export function Bars({ columns, label, tones, names, compact, now, missingLabel }: {

  /** spoken: said and shown under the pointer instead of the bare number. */
  columns: { label: string; values: number[]; short?: string; missing?: boolean; spoken?: string }[];
  label: string;
  tones?: Tone[];

  names?: string[];

  compact?: boolean;

  /** The last column is now: it takes the full colour and the earlier ones a lighter step of it. */
  now?: boolean;

  missingLabel?: string;
}) {
  const max = Math.max(1, ...columns.filter((column) => !column.missing).map((column) => column.values.reduce((sum, value) => sum + value, 0)));

  const groups: { start: number; count: number }[] = [];
  columns.forEach((column, index) => {
    const last = groups.at(-1);
    if (column.missing && last && columns[last.start].missing && last.start + last.count === index) last.count += 1;
    else groups.push({ start: index, count: 1 });
  });
  return <figure className="nh-bars" data-compact={compact || undefined} data-now={now || undefined} aria-label={label}>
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
      const spoken = column.spoken !== undefined ? column.spoken : column.values.length > 1 && names ? column.values.map((value, segment) => `${names[segment] ?? ""} ${value}`).join(", ") : String(column.values.reduce((sum, value) => sum + value, 0));
      return <li key={index} title={`${column.label}: ${spoken}`}>
        <span className="nh-bar-stack" style={{ height: pct(column.values.reduce((sum, value) => sum + value, 0), max) }}>
          {column.values.map((value, segment) => value > 0 && <span key={segment} className="nh-bar" data-tone={tones?.[segment] ?? "accent"} style={{ flexGrow: value }} />)}
        </span>
        {!compact && <small aria-hidden="true">{column.short ?? column.label}</small>}
        <span className="sr-only">{`${column.label}: ${spoken}`}</span>
      </li>;
    })}</ol>
  </figure>;
}

export function DotStrip({ dots, label }: { dots: { key: string; tone: Tone; label: string }[]; label: string }) {
  return <ol className="nh-dots" aria-label={label}>
    {dots.map((dot) => <li key={dot.key} data-tone={dot.tone} title={dot.label}><span className="sr-only">{dot.label}</span></li>)}
  </ol>;
}

export type Part = { key: string; label: string; value: number; tone: Tone; /** The value as written in the legend; the number itself when left out. */ text?: string };

export type Dial = {
  key: string;
  label: string;
  sub?: string;
  /** Short text in the dial. */
  value: string;
  /** How far round (0 to 1); undefined when the limit is unknown (drawn dashed, never as empty). */
  fraction?: number;
  tone: Tone;
  /** Said instead of the short text. */
  spoken: string;
  onClick?: () => void;
};

/** One dial per thing that runs against a limit: it fills as the time goes. */
export function Dials({ dials, label }: { dials: readonly Dial[]; label: string }) {
  return <ul className="nh-dials" data-count={dials.length} aria-label={label}>{dials.map((dial) => {
    const body = <>
      <span className="nh-dial-plot" aria-hidden="true">
        <svg viewBox="0 0 100 100">
          <circle className="nh-dial-track" data-unknown={dial.fraction === undefined || undefined} cx="50" cy="50" r="42" />
          {dial.fraction !== undefined && <circle className="nh-dial-arc" data-tone={dial.tone} cx="50" cy="50" r="42" pathLength={100} strokeDasharray={`${Math.max(1, Math.min(1, dial.fraction) * 100)} 100`} />}
        </svg>
        <b>{dial.value}</b>
      </span>
      <span className="nh-dial-name"><strong>{dial.label}</strong>{dial.sub && <small>{dial.sub}</small>}<span className="sr-only">{dial.spoken}</span></span>
    </>;
    return <li key={dial.key}>{dial.onClick
      ? <button type="button" className="nh-dial" title={`${dial.label}: ${dial.spoken}`} onClick={dial.onClick}>{body}</button>
      : <div className="nh-dial" title={`${dial.label}: ${dial.spoken}`}>{body}</div>}</li>;
  })}</ul>;
}

/** Parts of one whole as a single bar, with every part's value written under it. */
export function SplitBar({ parts, label, plain }: { parts: readonly Part[]; label: string; /** The values are already written elsewhere on the card. */ plain?: boolean }) {
  const shown = parts.filter((part) => part.value > 0);
  return <figure className="nh-split-bar" aria-label={label}>
    <span className="nh-split-bar-track" aria-hidden="true">{shown.map((part) => <i key={part.key} data-tone={part.tone} style={{ flexGrow: part.value }} />)}</span>
    <figcaption className={plain ? "sr-only" : undefined}>{parts.map((part) => <span key={part.key} data-tone={part.tone} title={`${part.label} ${part.text ?? part.value}`}><i aria-hidden="true" /><span>{part.label}</span> <b>{part.text ?? part.value}</b></span>)}</figcaption>
  </figure>;
}

/** How long or how much, next to the thing's name. The value is written beside it, so the bar itself is not read out. */
export function Meter({ share, tone = "accent" }: { share: number; tone?: Tone }) {
  return <span className="nh-meter" aria-hidden="true"><i data-tone={tone} style={{ width: `${Math.max(2, Math.min(100, share * 100))}%` }} /></span>;
}

/** Commits behind to the left of the middle, ahead to the right. */
export function Diverge({ behind, ahead, max }: { behind: number | null; ahead: number | null; max: number }) {
  const side = (value: number | null) => `${value ? Math.max(8, (value / Math.max(1, max)) * 100) : 0}%`;
  return <span className="nh-diverge" aria-hidden="true" data-unknown={behind === null || ahead === null || undefined}>
    <span><i data-side="behind" style={{ width: side(behind) }} /></span><span><i data-side="ahead" style={{ width: side(ahead) }} /></span>
  </span>;
}

/** One block per thing to do, filled as they are done. Many things become one bar. */
export function Blocks({ done, overdue, total }: { done: number; overdue: number; total: number }) {
  if (total > 14) return <span className="nh-blocks" aria-hidden="true">{[["done", done], ["failed", overdue], ["", total - done - overdue]].map(([tone, count]) => Number(count) > 0 && <i key={tone} data-tone={tone || undefined} style={{ flexGrow: Number(count) }} />)}</span>;
  return <span className="nh-blocks" aria-hidden="true">{Array.from({ length: total }, (_, index) => <i key={index} data-tone={index < done ? "done" : index < done + overdue ? "failed" : undefined} />)}</span>;
}

/** The mark of a result: its shape differs as well as its colour. */
export const ResultMark = ({ tone }: { tone: Tone }) => <i className="nh-result" data-tone={tone} aria-hidden="true" />;

export type HeatRow = { key: string; label: string; /** The row's total as written ("—" when unknown). */ total: string; cells: { label: string; /** undefined: not loaded. */ value?: number }[] };

/** Counts over two time scales (a day per row, hours across): darker is more. */
export function Heatmap({ rows, label, ticks, less, more }: { rows: readonly HeatRow[]; label: string; ticks: readonly { at: number; label: string }[]; less: string; more: (max: number) => string }) {
  const columns = Math.max(1, ...rows.map((row) => row.cells.length));
  const max = Math.max(1, ...rows.flatMap((row) => row.cells.map((cell) => cell.value ?? 0)));
  const level = (value: number | undefined) => value === undefined ? "none" : value === 0 ? 0 : Math.max(1, Math.ceil((value / max) * 4));
  return <figure className="nh-heat" aria-label={label}>
    <div className="nh-heat-ticks" aria-hidden="true"><span />
      <div>{ticks.map((tick) => <small key={tick.label} style={{ left: `${(tick.at / columns) * 100}%` }}>{tick.label}</small>)}</div><span /></div>
    <ul>{rows.map((row) => <li key={row.key}>
      <small aria-hidden="true">{row.label}</small>
      <span className="nh-heat-cells" aria-hidden="true">{row.cells.map((cell) => <i key={cell.label} data-level={level(cell.value)} title={cell.label} />)}</span>
      <b aria-hidden="true">{row.total}</b>
      <span className="sr-only">{`${row.label}: ${row.total}`}</span>
    </li>)}</ul>
    <figcaption aria-hidden="true"><small>{less}</small>{[0, 1, 2, 3, 4].map((step) => <i key={step} data-level={step} />)}<small>{more(max)}</small></figcaption>
  </figure>;
}

const DIFF_SQUARES = 5;

/** Five squares split into added and removed, as on a diff: how much of a file's change is each. */
export function DiffSquares({ added, deleted }: { added?: number; deleted?: number }) {
  const known = added !== undefined && deleted !== undefined;
  const total = known ? added + deleted : 0;
  let plus = total ? Math.round(((added ?? 0) / total) * DIFF_SQUARES) : 0;
  // A side that has any lines keeps at least one square.
  if (total && added && !plus) plus = 1;
  if (total && deleted && plus === DIFF_SQUARES) plus = DIFF_SQUARES - 1;
  return <span className="nh-squares" aria-hidden="true">{Array.from({ length: DIFF_SQUARES }, (_, index) =>
    <i key={index} data-tone={!total ? undefined : index < plus ? "added" : "deleted"} data-unknown={known ? undefined : ""} />)}</span>;
}

/** Short facts in a row: a figure and what it counts. */
export function Facts({ items }: { items: readonly { key: string; label: string; value: string }[] }) {
  return <dl className="nh-facts">{items.map((item) => <div key={item.key}><dt>{item.label}</dt><dd>{item.value}</dd></div>)}</dl>;
}

export type TimeBand = { key: string; start: number; end: number; tone: Tone; label: string; stuck?: boolean; quiet?: number };
export type TimeBandRow = { key: string; label: string; bands: TimeBand[]; spoken: string; note?: string };

export function TimeBands({ rows, from, to, now, ticks, label, nowLabel }: {
  rows: TimeBandRow[];
  from: number;
  to: number;
  now: number;
  ticks: { at: number; label: string }[];
  label: string;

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

