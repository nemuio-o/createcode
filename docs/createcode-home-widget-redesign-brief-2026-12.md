# Home widget redesign brief (v0.10.1, 2026-12-14)

Input for the widget catalog redesign. Decided by the user unless marked "proposal".

## User decisions

1. Home should feel like the iPhone Home Screen with widgets: visually clear at a glance, and the user chooses what to place.
2. Remove the fixed small / medium / large sizes. The user resizes a widget freely by dragging its corner, snapping to grid cells (iOS 18 style grabber). Size is saved as columns x rows.
3. **One widget = one information vector.** The display form follows the type of information, not the size. Size only changes how much of that same vector is shown (more items, more detail of the same dimension). Never add a different vector when the widget grows.
   - Example of the mistake to avoid: "Waiting for you" grew from a list of waiting items into list + wait-time bars. The list (which items wait) and the wait time (how long they wait) are different vectors, so they are different widgets.
4. Existing "views" that switch between two vectors inside one widget (approvals list/ages, results list/share, changes list/lines, github list/signals, usage total/daily, activity week/today, timeline 6h/24h) must be re-examined: if the two views answer different questions, split them into separate widgets.

## Apple HIG facts to follow (developer.apple.com/design/human-interface-guidelines/widgets)

- One simple idea per widget, timely changing content, tied to the core purpose.
- Larger sizes show more information about the same idea; do not just stretch small content; do not add unrelated information.
- Balance density: not sparse, not crowded.
- Small: a single tap target. Larger: several targets (each row deep-links to its object). Inline buttons/toggles may act without opening the app, kept simple.
- Margins 16 (11 for grouped graphics), text >= 11pt, live text.
- Color enhances, never carries meaning alone (pair with icon/text). Tinted/clear modes remove color, so the design must survive desaturation.
- Show "updated N min ago" when people look more often than data refreshes. Loading = skeleton shapes, never stale data hidden behind placeholders.
- Gallery: real-data previews, descriptions start with a verb.

## CreateCode constraints

- Objects: Project, Thread, Provider/Model. Rows name the object (thread title + project), never internal IDs or raw paths.
- `DESIGN.md` tokens only; English source strings in `t(en, ja)`; no emoji; unknown values shown as "—", never 0.
- Grid: cell >= 120 x 96 px, gap 12, up to 12 columns on desktop; Home must fit without scrolling.
- Actions that change state (approve, deny, stop) go through the existing decision-box confirmation flow.
- Chart primitives available in `desktop/frontend/src/features/home/next/charts.tsx` (vertical bars, horizontal bars, dot strip, share band).

## Display grammar by information type (proposal, to be validated)

| Information type | Form at smallest size | How it grows |
|---|---|---|
| Count of objects needing attention | big number + icon | number + top item -> list of items (rows) |
| List of objects (threads, PRs, files) | top item | more rows, then per-row secondary facts and inline action |
| Duration / age per object | longest age as a number | horizontal bars per object, sorted |
| Ratio / outcome mix | percent or "4 / 5" | share band -> band with legend |
| Time series (activity, usage per day) | today's value | sparkline -> bars over a longer window |
| Status of systems (connected / broken) | single state glyph + word | list of systems with state |
| Free text (notes, plans) | first line | more lines, then editable |
