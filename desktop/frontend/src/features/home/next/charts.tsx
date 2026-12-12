export type Tone = "done" | "failed" | "running" | "needs" | "stopped" | "unknown" | "accent" | "added" | "deleted";

const pct = (value: number, max: number) => `${Math.max(0, Math.min(100, (value / Math.max(max, 1)) * 100))}%`;

export function Bars({ columns, label, tones, names, compact, missingLabel }: {

  columns: { label: string; values: number[]; short?: string; missing?: boolean }[];
  label: string;
  tones?: Tone[];

  names?: string[];

  compact?: boolean;

  missingLabel?: string;
}) {
  const max = Math.max(1, ...columns.filter((column) => !column.missing).map((column) => column.values.reduce((sum, value) => sum + value, 0)));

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

  display: string;

  segments: { value: number; tone: Tone }[];
  sub?: string;
  onClick?: () => void;
};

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

export function DotStrip({ dots, label }: { dots: { key: string; tone: Tone; label: string }[]; label: string }) {
  return <ol className="nh-dots" aria-label={label}>
    {dots.map((dot) => <li key={dot.key} data-tone={dot.tone} title={dot.label}><span className="sr-only">{dot.label}</span></li>)}
  </ol>;
}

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

