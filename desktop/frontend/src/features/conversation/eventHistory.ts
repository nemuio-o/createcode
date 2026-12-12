import type { EventRow } from "../../api";

export type EventPage = { items: EventRow[] | null };
export type EventHistoryResult = { events: EventRow[]; complete: boolean };

export async function loadEventHistory(
  session: string,
  fetchPage: (since: number, limit: number) => Promise<EventPage>,
): Promise<EventHistoryResult> {
  const limit = 500;
  const pages = 20;
  const events = new Map<number, EventRow>();
  let since = 0;
  for (let page = 0; page < pages; page++) {
    const rows = (await fetchPage(since, limit)).items || [];
    const matching = rows.filter((event) => event.session === session && event.id > since);
    for (const event of matching) events.set(event.id, event);
    const lastID = Math.max(since, ...rows.map((event) => event.id));
    if (rows.length < limit || lastID === since) {
      return { events: [...events.values()].sort((a, b) => a.id - b.id), complete: true };
    }
    since = lastID;
  }
  return { events: [...events.values()].sort((a, b) => a.id - b.id), complete: false };
}

export async function loadExactEvent(
  session: string,
  id: number,
  fetchPage: (since: number, limit: number) => Promise<EventPage>,
): Promise<EventRow | undefined> {
  const rows = (await fetchPage(Math.max(0, id - 1), 1)).items || [];
  return rows.find((event) => event.session === session && event.id === id);
}

export function mergeSessionEvents(
  current: EventRow[],
  incoming: EventRow[],
  session: string,
): EventRow[] {
  const byID = new Map(current.filter((event) => event.session === session).map((event) => [event.id, event]));
  for (const event of incoming) {
    if (event.session === session) byID.set(event.id, event);
  }
  return [...byID.values()].sort((a, b) => a.id - b.id);
}

export function parseLiveEvent(event: MessageEvent<string>, session: string): EventRow | undefined {
  const id = Number(event.lastEventId);
  if (!Number.isSafeInteger(id) || id <= 0) return undefined;
  let payload = event.data;
  try {
    payload = JSON.stringify(JSON.parse(event.data));
  } catch {
    payload = JSON.stringify(event.data);
  }
  return {
    id,
    session,
    type: event.type,
    payload,
    ts: 0,
  };
}
