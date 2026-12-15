import { useEffect, useRef, useState, type ReactNode } from "react";
import { createRoot } from "react-dom/client";
import { Square, SquareCheck, X } from "lucide-react";
import { Ring, type Tone } from "../charts";
import FitList from "../FitList";
import {
  addTodo, clearDoneTodos, noteOf, reloadNote, reloadTodos, setNoteText, todosOf, toggleTodo, useNote, useTodos, type Todo,
} from "../localNotes";
import type { Cells } from "../gridLayout";
import type { WidgetImpl, WidgetView, Translate, NextHomeData, NextHomeActions } from "../widgetTypes";
import type { WidgetKindId } from "../widgetKinds";
import { DAY, UNKNOWN, feedIn, isOneByOne, localDay, ms, rowsFit, updatedText } from "../widgetUtils";

// Personal family: to-dos, this week's to-dos, note, news.
// To-dos and the note live in localStorage (localNotes.ts). Their bodies subscribe to
// the store, so the counts they show change as soon as a box is ticked; the header
// therefore carries no count (it would only refresh with the board).

const NEWS_PATH = "/ui/news";

// ---------- Sizes (catalog breakpoints) ----------

/** 3x2 and larger: the full form (inline add field, editing). */
const isFull = (cells: Cells) => cells.w >= 3 && cells.h >= 2;
/** To-do rows for the list form: 2x1 -> 2, 2x2 -> 4, taller -> more (at most 10). */
const todoRows = (cells: Cells) => cells.h === 1 ? 2 : cells.h === 2 ? 4 : Math.min(10, rowsFit(cells.h));
/** News rows: 2x1 -> 2, 2x2 and taller (up to 2 columns) -> 5, 3x2 and larger -> 10. */
const newsRows = (cells: Cells) => isFull(cells) ? 10 : cells.h === 1 ? 2 : 5;

// ---------- Dates ----------

function dayLabel(day: string, language: string) {
  const [year, month, date] = day.split("-").map(Number);
  return new Date(year, month - 1, date).toLocaleDateString(language || undefined, { month: "numeric", day: "numeric" });
}

/** First day of the week for the locale as Date.getDay() (0 = Sunday); Monday when unknown. */
export function weekStartsOn(language: string): number {
  try {
    const locale = new Intl.Locale(language || (typeof navigator !== "undefined" ? navigator.language : "") || "en") as Intl.Locale & { getWeekInfo?: () => { firstDay?: number }; weekInfo?: { firstDay?: number } };
    const first = locale.getWeekInfo?.().firstDay ?? locale.weekInfo?.firstDay;
    if (typeof first === "number" && first >= 1 && first <= 7) return first % 7;
  } catch { /* fall through */ }
  return 1;
}

/** The calendar week containing `now`, as local days [first, last]. */
export function weekOf(now: number, language: string): [string, string] {
  const start = new Date(now);
  start.setHours(0, 0, 0, 0);
  start.setDate(start.getDate() - (start.getDay() - weekStartsOn(language) + 7) % 7);
  const end = new Date(start);
  end.setDate(end.getDate() + 6);
  return [localDay(start.getTime()), localDay(end.getTime())];
}

/** Open to-dos, nearest due date first; to-dos without a date come last, in the order they were added. */
export function openTodos(todos: readonly Todo[], keep: (todo: Todo) => boolean = () => false): Todo[] {
  return todos.map((todo, index) => ({ todo, index })).filter(({ todo }) => !todo.done || keep(todo))
    .sort((a, b) => (a.todo.due || "9999-99-99").localeCompare(b.todo.due || "9999-99-99") || a.index - b.index)
    .map(({ todo }) => todo);
}

const isOverdue = (todo: Todo, today: string) => !todo.done && !!todo.due && todo.due < today;

// ---------- Sheet (tap-to-open popover) ----------

function Sheet({ title, onClose, t, children }: { title: string; onClose: () => void; t: Translate; children: ReactNode }) {
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    const node = ref.current;
    if (!node) return;
    try { if (typeof node.showModal === "function") node.showModal(); else node.setAttribute("open", ""); }
    catch { node.setAttribute("open", ""); }
    return () => { if (node.open && typeof node.close === "function") node.close(); };
  }, []);
  return <dialog ref={ref} className="dialog" aria-label={title} onCancel={(event) => { event.preventDefault(); onClose(); }}>
    <div className="dialog-header">
      <h2>{title}</h2>
      <button type="button" className="icon" aria-label={t("Close", "閉じる")} onClick={onClose}><X size={18} aria-hidden="true" /></button>
    </div>
    <div className="dialog-body nh-notes">{children}</div>
  </dialog>;
}

/** Opens a sheet outside the widget (Home itself never scrolls); focus returns to the opener on close. */
export function openSheet(render: (close: () => void) => ReactNode) {
  if (typeof document === "undefined") return;
  const host = document.createElement("div");
  document.body.append(host);
  const root = createRoot(host);
  const opener = document.activeElement instanceof HTMLElement ? document.activeElement : null;
  let closed = false;
  const close = () => {
    if (closed) return;
    closed = true;
    queueMicrotask(() => { root.unmount(); host.remove(); opener?.focus(); });
  };
  root.render(render(close));
}

// ---------- To-do rows ----------

function TodoRow({ todo, today, server, language, t }: { todo: Todo; today: string; server: string; language: string; t: Translate }) {
  const overdue = isOverdue(todo, today);
  const Icon = todo.done ? SquareCheck : Square;
  return <button type="button" role="checkbox" aria-checked={todo.done} className="nh-row" onClick={() => toggleTodo(server, todo.id)}
    aria-label={todo.due ? `${todo.label}, ${overdue ? t("overdue", "期限切れ") : t("due", "期日")} ${dayLabel(todo.due, language)}` : todo.label}>
    <Icon size={16} aria-hidden="true" />
    <span className="nh-row-main"><strong title={todo.label}>{todo.label}</strong></span>
    {overdue ? <span className="nh-flag" aria-hidden="true">{t("Overdue", "期限切れ")}</span>
      : todo.due ? <span className="nh-row-meta" aria-hidden="true">{dayLabel(todo.due, language)}</span> : null}
  </button>;
}

/** Open to-dos plus the ones ticked while this list is shown (in place), so a mistaken tick can be undone. */
function useShownTodos(todos: readonly Todo[], filter?: (todo: Todo) => boolean) {
  const [kept, setKept] = useState<ReadonlySet<string>>(() => new Set());
  const shown = openTodos(todos.filter((todo) => !filter || filter(todo)), (todo) => kept.has(todo.id));
  const keep = (todo: Todo) => { if (!todo.done) setKept((current) => new Set(current).add(todo.id)); };
  return { shown, keep };
}

function AddTodo({ server, disabled, t }: { server: string; disabled: boolean; t: Translate }) {
  const [label, setLabel] = useState("");
  const [due, setDue] = useState("");
  return <form className="nh-notes-add" onSubmit={(event) => { event.preventDefault(); if (!label.trim()) return; addTodo(server, label, due); setLabel(""); setDue(""); }}>
    <input aria-label={t("New to-do", "新しいやること")} placeholder={t("Add a to-do", "やることを足す")} value={label} maxLength={300} disabled={disabled} onChange={(event) => setLabel(event.target.value)} />
    <input type="date" aria-label={t("Due date", "期日")} value={due} disabled={disabled} onChange={(event) => setDue(event.target.value)} />
    <button type="submit" className="secondary" disabled={disabled || !label.trim()}>{t("Add", "足す")}</button>
  </form>;
}

function SaveNote({ saveFailed, migrationSkipped, t }: { saveFailed: boolean; migrationSkipped?: boolean; t: Translate }) {
  if (saveFailed) return <p className="nh-note" role="status">{t("Could not save", "保存できませんでした")}</p>;
  if (migrationSkipped) return <p className="nh-note" role="status">{t("Earlier to-dos could not be read, so they were left as they are.", "以前のやることを読めなかったため、そのままにしています。")}</p>;
  return null;
}

function DoneLine({ server, done, t }: { server: string; done: number; t: Translate }) {
  if (!done) return null;
  return <p className="nh-note nh-notes-add">
    <span>{t(`${done} done`, `済み ${done} 件`)}</span>
    <button type="button" className="secondary" onClick={() => clearDoneTodos(server)}>{t("Clear done", "済みを消す")}</button>
  </p>;
}

function TodoSheet({ server, language, today, title, filter, close, t }: { server: string; language: string; today: string; title: string; filter?: (todo: Todo) => boolean; close: () => void; t: Translate }) {
  const state = useTodos(server);
  const { shown, keep } = useShownTodos(state.todos, filter);
  const done = state.todos.filter((todo) => todo.done).length;
  return <Sheet title={title} onClose={close} t={t}>
    {!filter && <AddTodo server={server} disabled={state.readFailed} t={t} />}
    {shown.length
      ? <ul className="nh-rows">{shown.map((todo) => <li key={todo.id} onClickCapture={() => keep(todo)}><TodoRow todo={todo} today={today} server={server} language={language} t={t} /></li>)}</ul>
      : <p className="nh-note">{filter ? t("Nothing is due this week.", "今週が期日のものはありません。") : t("Nothing left to do.", "残っているやることはありません。")}</p>}
    {!filter && <DoneLine server={server} done={done} t={t} />}
    <SaveNote saveFailed={state.saveFailed} t={t} />
  </Sheet>;
}

function openTodoSheet(server: string, language: string, today: string, t: Translate, week?: [string, string]) {
  const filter = week ? (todo: Todo) => !!todo.due && todo.due >= week[0] && todo.due <= week[1] : undefined;
  const title = week ? t("This week's to-dos", "今週の進み") : t("To-do", "やること");
  openSheet((close) => <TodoSheet server={server} language={language} today={today} title={title} filter={filter} close={close} t={t} />);
}

// ---------- To-do widget ----------

function TodosBody({ cells, server, language, now, t }: { cells: Cells; server: string; language: string; now: number; t: Translate }) {
  const state = useTodos(server);
  const today = localDay(now);
  const { shown, keep } = useShownTodos(state.todos);
  const open = openTodos(state.todos);
  const done = state.todos.length - open.length;
  const openList = () => openTodoSheet(server, language, today, t);

  if (isOneByOne(cells)) {
    const next = open[0];
    if (!next) return <button type="button" className="nh-row" onClick={openList} aria-label={t("No to-dos left. Open the list", "残りなし。一覧を開く")}>
      <span className="nh-row-main"><strong>{UNKNOWN}</strong><small>{t("None left", "残りなし")}</small></span>
    </button>;
    const more = open.length - 1;
    const overdue = isOverdue(next, today);
    return <button type="button" className="nh-row" onClick={openList}
      aria-label={t(`Next to-do: ${next.label}${overdue ? ", overdue" : ""}. ${more} more. Open the list`, `次のやること：${next.label}${overdue ? "（期限切れ）" : ""}。ほか ${more} 件。一覧を開く`)}>
      <span className="nh-row-main"><strong title={next.label}>{next.label}</strong>
        <small>{overdue ? t("Overdue", "期限切れ") : more > 0 ? t(`${more} more`, `ほか ${more} 件`) : t("Last one", "最後の 1 件")}</small></span>
    </button>;
  }

  const rows = (limit: number) => shown.slice(0, limit).map((todo) => ({
    key: todo.id,
    node: <span onClickCapture={() => keep(todo)}><TodoRow todo={todo} today={today} server={server} language={language} t={t} /></span>,
  }));

  if (isFull(cells)) {
    return <div className="nh-chart-stack">
      <AddTodo server={server} disabled={state.readFailed} t={t} />
      {shown.length ? <FitList items={rows(10)} total={shown.length} t={t} /> : <p className="nh-note">{t("Nothing left to do. Add one above.", "残っているやることはありません。上で足せます。")}</p>}
      <DoneLine server={server} done={done} t={t} />
      <SaveNote saveFailed={state.saveFailed} migrationSkipped={state.migrationSkipped} t={t} />
    </div>;
  }

  if (!shown.length) return <div className="nh-notes">
    <button type="button" className="nh-row" onClick={openList}><span className="nh-row-main"><strong>{t("Add a to-do", "やることを足す")}</strong><small>{t("Nothing left to do", "残りなし")}</small></span></button>
    <SaveNote saveFailed={state.saveFailed} migrationSkipped={state.migrationSkipped} t={t} />
  </div>;
  return <div className="nh-chart-stack">
    <FitList items={rows(todoRows(cells))} total={shown.length} t={t} />
    <SaveNote saveFailed={state.saveFailed} t={t} />
  </div>;
}

function todosView({ cells, data, actions, t, language }: { cells: Cells; data: NextHomeData; actions: NextHomeActions; t: Translate; language: string }): WidgetView {
  const state = todosOf(data.server);
  if (state.readFailed) return { state: "failed", answer: UNKNOWN, message: t("Saved to-dos could not be read. They were not changed.", "保存したやることを読めませんでした。変更はしていません。"), retry: () => { reloadTodos(data.server); actions.refresh(); } };
  const today = localDay(data.now);
  const overdue = state.todos.some((todo) => isOverdue(todo, today));
  const list = !isOneByOne(cells) && !isFull(cells) ? { label: t("List", "一覧"), onClick: () => openTodoSheet(data.server, language, today, t) } : undefined;
  return { state: "ready", tone: overdue ? "warn" : "neutral", action: list, children: <TodosBody cells={cells} server={data.server} language={language} now={data.now} t={t} /> };
}

// ---------- This week's to-dos ----------

export function weekCounts(todos: readonly Todo[], now: number, language: string) {
  const [first, last] = weekOf(now, language);
  const today = localDay(now);
  const week = todos.filter((todo) => !!todo.due && todo.due >= first && todo.due <= last);
  const done = week.filter((todo) => todo.done).length;
  const overdue = week.filter((todo) => isOverdue(todo, today)).length;
  return { week: [first, last] as [string, string], total: week.length, done, overdue, open: week.length - done - overdue };
}

function WeekBody({ cells, server, language, now, t }: { cells: Cells; server: string; language: string; now: number; t: Translate }) {
  const state = useTodos(server);
  const counts = weekCounts(state.todos, now, language);
  const openList = () => openTodoSheet(server, language, localDay(now), t, counts.week);
  if (cells.w === 1) {
    return <button type="button" className="nh-row" onClick={openList}
      aria-label={counts.total ? t(`${counts.done} of ${counts.total} done this week. Open the list`, `今週 ${counts.total} 件中 ${counts.done} 件済み。一覧を開く`) : t("Nothing due this week. Open the list", "今週が期日のものはありません。一覧を開く")}>
      <span className="nh-row-main"><strong>{counts.total ? `${counts.done} / ${counts.total}` : UNKNOWN}</strong><small>{t("Done this week", "今週済み")}</small></span>
    </button>;
  }
  if (!counts.total) return <p className="nh-note">{UNKNOWN} {t("Nothing is due this week.", "今週が期日のものはありません。")}</p>;
  const parts: { key: string; label: string; value: number; tone: Tone }[] = [
    { key: "done", label: t("Done", "済み"), value: counts.done, tone: "done" },
    { key: "open", label: t("Not done", "未済"), value: counts.open, tone: "unknown" },
    { key: "overdue", label: t("Overdue", "期限切れ"), value: counts.overdue, tone: "failed" },
  ];
  return <Ring parts={parts} center={cells.h === 1 ? undefined : `${counts.done} / ${counts.total}`} label={t(`This week: ${counts.done} of ${counts.total} done`, `今週：${counts.total} 件中 ${counts.done} 件済み`)} />;
}

function weekView({ cells, data, actions, t, language }: { cells: Cells; data: NextHomeData; actions: NextHomeActions; t: Translate; language: string }): WidgetView {
  const state = todosOf(data.server);
  if (state.readFailed) return { state: "failed", answer: UNKNOWN, message: t("Saved to-dos could not be read. They were not changed.", "保存したやることを読めませんでした。変更はしていません。"), retry: () => { reloadTodos(data.server); actions.refresh(); } };
  const counts = weekCounts(state.todos, data.now, language);
  const list = cells.w > 1 ? { label: t("List", "一覧"), onClick: () => openTodoSheet(data.server, language, localDay(data.now), t, counts.week) } : undefined;
  return { state: "ready", tone: counts.overdue ? "warn" : counts.total && counts.done === counts.total ? "done" : "neutral", action: list, children: <WeekBody cells={cells} server={data.server} language={language} now={data.now} t={t} /> };
}

// ---------- Note ----------

function NoteEditor({ server, t }: { server: string; t: Translate }) {
  const state = useNote(server);
  return <>
    <div className="nh-note-text">
      <textarea aria-label={t("Note", "メモ")} value={state.text} disabled={state.readFailed} maxLength={10000}
        placeholder={t("Anything to remember", "覚えておくこと")} onChange={(event) => setNoteText(server, event.target.value)} />
    </div>
    <SaveNote saveFailed={state.saveFailed} t={t} />
  </>;
}

function NoteBody({ cells, server, t }: { cells: Cells; server: string; t: Translate }) {
  const state = useNote(server);
  if (isFull(cells)) return <div className="nh-notes"><NoteEditor server={server} t={t} /></div>;
  const edit = () => openSheet((close) => <Sheet title={t("Note", "メモ")} onClose={close} t={t}><NoteEditor server={server} t={t} /></Sheet>);
  const lines = state.text.split(/\r?\n/).map((line) => line.trim()).filter(Boolean);
  const shown = isOneByOne(cells) ? lines.slice(0, 1) : lines.slice(0, cells.h * 3);
  return <div className="nh-notes">
    <button type="button" className="nh-row" onClick={edit} aria-label={lines.length ? t(`Edit note: ${lines[0]}`, `メモを編集：${lines[0]}`) : t("Write a note", "メモを書く")}>
      <span className="nh-row-main">
        {shown.length ? shown.map((line, index) => index === 0 ? <strong key={index} title={line}>{line}</strong> : <small key={index}>{line}</small>)
          : <small>{t("Write a note", "メモを書く")}</small>}
      </span>
    </button>
    <SaveNote saveFailed={state.saveFailed} t={t} />
  </div>;
}

function noteView({ cells, data, actions, t }: { cells: Cells; data: NextHomeData; actions: NextHomeActions; t: Translate }): WidgetView {
  const state = noteOf(data.server);
  if (state.readFailed) return { state: "failed", answer: UNKNOWN, message: t("The saved note could not be read. It was not changed.", "保存したメモを読めませんでした。変更はしていません。"), retry: () => { reloadNote(data.server); actions.refresh(); } };
  return { state: "ready", children: <NoteBody cells={cells} server={data.server} t={t} /> };
}

// ---------- News ----------

export type NewsItem = { title: string; url: string; published: number; host: string };

export function safeLink(value: string) {
  try { const url = new URL(value); return ["https:", "http:"].includes(url.protocol) && !url.username && !url.password ? url.href : ""; }
  catch { return ""; }
}

const record = (value: unknown) => value && typeof value === "object" && !Array.isArray(value) ? value as Record<string, unknown> : undefined;
const text = (value: unknown) => typeof value === "string" ? value : "";

/** Feed items with a title, newest first (items without a date last). */
export function newsItems(value: unknown): NewsItem[] {
  const items = record(value)?.items;
  if (!Array.isArray(items)) return [];
  return items.map(record).flatMap((item) => {
    if (!item || !text(item.title).trim()) return [];
    const url = text(item.url);
    const parsed = Date.parse(text(item.published));
    let host = "";
    try { host = safeLink(url) ? new URL(url).hostname.replace(/^www\./, "") : ""; } catch { host = ""; }
    return [{ title: text(item.title).trim(), url, published: Number.isNaN(parsed) ? 0 : parsed, host: host || text(item.source) }];
  }).sort((a, b) => b.published - a.published);
}

function openArticle(url: string) {
  const safe = safeLink(url);
  if (safe) window.open(safe, "_blank", "noopener,noreferrer");
}

function NewsRow({ item, now, language, t }: { item: NewsItem; now: number; language: string; t: Translate }) {
  const date = item.published ? new Date(item.published).toLocaleDateString(language || undefined, { month: "numeric", day: "numeric" }) : UNKNOWN;
  const fresh = item.published > 0 && now - item.published < DAY;
  const sub = [item.host, date].filter(Boolean).join(" · ");
  const main = <><span className="nh-row-main"><strong title={item.title}>{item.title}</strong><small>{sub}</small></span>{fresh && <span className="nh-flag">{t("New", "新着")}</span>}</>;
  return safeLink(item.url)
    ? <button type="button" className="nh-row" onClick={() => openArticle(item.url)} aria-label={t(`${item.title}, ${sub}${fresh ? ", new" : ""}. Opens in the browser`, `${item.title}、${sub}${fresh ? "、新着" : ""}。ブラウザで開く`)}>{main}</button>
    : <div className="nh-row">{main}</div>;
}

function newsView({ cells, data, actions, t, language }: { cells: Cells; data: NextHomeData; actions: NextHomeActions; t: Translate; language: string }): WidgetView {
  const feed = feedIn(data, NEWS_PATH);
  if (!feed || feed.state === "loading") {
    return data.connected ? { state: "loading" } : { state: "unavailable", answer: UNKNOWN, message: t("Not connected to the server.", "サーバーに接続していません。") };
  }
  if (feed.state === "failed") return { state: "failed", answer: UNKNOWN, message: t("News could not be loaded.", "ニュースを読み込めませんでした。"), retry: actions.refresh };
  const value = record(feed.value);
  const settings = actions.openSettings ? { label: t("Settings", "設定"), onClick: actions.openSettings } : undefined;
  if (!text(value?.sourceURL)) return { state: "unavailable", answer: UNKNOWN, action: settings, message: t("Choose where news comes from in Settings.", "ニュースの読み先を設定で決めます。") };
  const items = newsItems(value);
  const one = isOneByOne(cells);
  const fetchedAt = typeof value?.fetchedAt === "number" && value.fetchedAt > 0 ? ms(value.fetchedAt) : feed.fetchedAt;
  const answerNote = one ? undefined : updatedText(fetchedAt, data.now, t);
  const partial = data.connected ? undefined : t("Not connected; showing the last list read.", "未接続のため、最後に読んだ一覧を出しています。");
  if (!items.length) return { state: "empty", answer: UNKNOWN, answerNote, message: t("No articles in the feed.", "フィードに記事がありません。") };
  if (one) return { state: "ready", partial, children: <NewsRow item={items[0]} now={data.now} language={language} t={t} /> };
  const shown = items.slice(0, newsRows(cells));
  return {
    state: "ready", answerNote, partial,
    children: <FitList items={shown.map((item, index) => ({ key: `${index}-${item.url}`, node: <NewsRow item={item} now={data.now} language={language} t={t} /> }))} total={Math.min(items.length, newsRows(cells))} t={t} />,
  };
}

export const IMPLS: Partial<Record<WidgetKindId, WidgetImpl>> = {
  "todos": { view: todosView },
  "week-progress": { view: weekView },
  "note": { view: noteView },
  "news": { view: newsView, feeds: () => [NEWS_PATH] },
};
