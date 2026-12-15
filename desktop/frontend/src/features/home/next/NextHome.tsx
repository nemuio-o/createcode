import { useEffect, useLayoutEffect, useRef, useState, type CSSProperties, type KeyboardEvent as ReactKeyboardEvent, type MouseEvent as ReactMouseEvent, type PointerEvent as ReactPointerEvent, type ReactNode } from "react";
import { ArrowUpFromLine, Check, Plus, X } from "lucide-react";
import { useI18n } from "../../../i18n";
import { useFeeds, type Feeds } from "./feeds";
import { migrateOldLayout, oldLayoutKey } from "./migrateOldHome";
import { projectKey, uniqueByFolder, useGitSummaries, type GitSummary } from "./gitSummary";
import { useGithubSummaries, type GithubSummary } from "./githubSummary";
import { GRID_GAP, gridColumns, layoutGrid, MAX_WIDGETS, OVERFLOW_ROW_HEIGHT, type Cells, type GridItem, type GridLayout, type Placement } from "./gridLayout";
import { addEntry, arrangeEntries, cannotAdd, defaultEntries, duplicateEntry, entryCells, holdEntry, homeOrderKey, MAX_COPIES, parseEntries, PROJECT_KINDS, projectEntries, removeEntry, restoreEntry, serializeEntries, setEntryProject, type HomeEntry } from "./homeOrder";
import WidgetFrame from "./WidgetFrame";
import { HomeMenu, MenuList } from "./HomeMenu";
import { CORNERS, nearestFree, freeCells, pushAside, transformRect, type Corner, type Mode, type Rect, type Spot } from "./editGeometry";
import { clampToKind, FAMILIES, WIDGET_KINDS, widgetKind, type WidgetKind, type WidgetKindId } from "./widgetKinds";
import type { NextHomeActions, NextHomeData, Translate, WidgetView } from "./widgetTypes";
import { changesProjectFor, feedContextFor, folderName } from "./widgetUtils";
import { feedPathsFor, widgetView } from "./widgetView";

type Board = { width: number; height: number };

function useBoardSize(): [React.RefObject<HTMLDivElement | null>, Board] {
  const ref = useRef<HTMLDivElement | null>(null);
  const [board, setBoard] = useState<Board>({ width: 0, height: 0 });
  useLayoutEffect(() => {
    const element = ref.current;
    if (!element) return;
    const measure = () => {
      const rect = element.getBoundingClientRect();
      const next = { width: Math.floor(rect.width), height: Math.floor(rect.height) };
      setBoard((current) => current.width === next.width && current.height === next.height ? current : next);
    };
    measure();
    if (typeof ResizeObserver === "undefined") {
      window.addEventListener("resize", measure);
      return () => window.removeEventListener("resize", measure);
    }
    const observer = new ResizeObserver(measure);
    observer.observe(element);
    return () => observer.disconnect();
  }, []);
  return [ref, board];
}

/** What App passes in; the board adds git, GitHub, feeds, project and time. */
export type NextHomeInput = Pick<NextHomeData,
  "approvals" | "questions" | "runs" | "sessions" | "projects" | "notices" | "sessionProjects"
  | "approvalsState" | "questionsState" | "noticesState" | "statusAt" | "loading" | "runState" | "connected">;

export type NextHomeProps = {
  serverURL: string;
  data: NextHomeInput;
  actions: NextHomeActions;
  top?: ReactNode;
  firstRun?: ReactNode;
  scope?: { path: string };
  header?: ReactNode;
};

/** Kinds that read the GitHub summary (repo, PRs, runs) of their project. */
const GITHUB_KINDS: ReadonlySet<WidgetKindId> = new Set<WidgetKindId>(["open-prs", "failing-checks", "ci-history"]);
/** Kinds that need per-file line counts from git status. */
const LINE_KINDS: ReadonlySet<WidgetKindId> = new Set<WidgetKindId>(["changed-lines"]);

const CHANGES_PROJECT_KEY = "createcode.homeNext.changesProject";
const UNDO_MS = 8000;

function readChangesProject() {
  try { return window.localStorage.getItem(CHANGES_PROJECT_KEY) || ""; } catch { return ""; }
}

const movedKey = (serverURL: string) => `createcode.home-next.moved.v1:${serverURL.replace(/\/+$/, "")}`;

function useHomeEntries(serverURL: string, project: boolean) {
  const key = homeOrderKey(serverURL) + (project ? ":project" : "");
  const read = (): HomeEntry[] => {
    try {
      const saved = parseEntries(window.localStorage.getItem(key));
      if (saved) return saved;
      if (project) return projectEntries();
      const migration = migrateOldLayout(window.localStorage.getItem(oldLayoutKey(serverURL)));
      window.localStorage.setItem(key, serializeEntries(migration.entries));
      if (migration.moved.length) window.localStorage.setItem(movedKey(serverURL), JSON.stringify(migration.moved));
      return migration.entries;
    } catch { return project ? projectEntries() : defaultEntries(); }
  };
  const [state, setState] = useState(() => ({ key, entries: read() }));
  if (state.key !== key) setState({ key, entries: read() });
  const save = (entries: HomeEntry[]) => {
    setState({ key, entries });
    try { window.localStorage.setItem(key, serializeEntries(entries)); } catch {  }
  };
  return [state.entries, save] as const;
}

const kindText = (text: { en: string; ja: string }, language: string) => language === "ja" ? text.ja : text.en;

type ProjectChoice = { value: string; projects: readonly { path: string; name: string }[]; onChange: (path: string) => void };

/** What edit mode adds to a card: the whole card is the thing to drag, its corners resize it, and one button takes it off. */
function EditControls({ name, at, size, onMoveKey, onRemove, project, corner, t }: { name: string; at: Spot; size: Cells; onMoveKey: (event: ReactKeyboardEvent<HTMLButtonElement>) => void; onRemove: () => void; project?: ProjectChoice; corner: (corner: Corner) => PointerHandlers; t: Translate }) {
  return <>
    <button type="button" className="nh-move" aria-describedby="nh-edit-hint" onKeyDown={onMoveKey}
      aria-label={t(`Move ${name}, column ${at.x + 1}, row ${at.y + 1}, ${size.w} by ${size.h}`, `${name}を動かす（${at.x + 1} 列目・${at.y + 1} 行目、${size.w}×${size.h}）`)} />
    {CORNERS.map((item) => <span key={item} className="nh-corner" data-corner={item} aria-hidden="true" {...corner(item)} />)}
    <button type="button" className="nh-edit-remove" aria-label={t(`Remove ${name}`, `${name}を外す`)} title={t("Remove", "外す")} onClick={onRemove}><X size={14} aria-hidden="true" /></button>
    {project && <select className="nh-edit-project" value={project.value} aria-label={t(`Project ${name} shows`, `${name}が見るプロジェクト`)} title={t("Project", "プロジェクト")} onChange={(event) => project.onChange(event.target.value)}>
      <option value="">{t("Home's project", "Home の既定のプロジェクト")}</option>
      {project.projects.map((item) => <option key={item.path} value={item.path}>{item.name}</option>)}
    </select>}
  </>;
}

const ARROWS: Record<string, [number, number]> = { ArrowRight: [1, 0], ArrowLeft: [-1, 0], ArrowDown: [0, 1], ArrowUp: [0, -1] };
/** Pointer travel (px) before a press on a card turns into a move. */
const MOVE_SLOP = 4;
/** Where a card's menu opens from the keyboard: just inside the card. */
const CARD_MENU_INSET = 24;
const moveButton = (uid: string) => `.nh-cell[data-uid="${CSS.escape(uid)}"] .nh-move`;

/** Where a drag started: a card on the board, an item on the holding shelf, or a kind in the gallery (a new widget). */
type Source = "board" | "shelf" | "gallery";
type Gesture = { uid: string; mode: Mode; source: Source; kind: WidgetKindId; size: Cells; from?: Rect; startX: number; startY: number; left: number; top: number; pitchX: number; pitchY: number; pointer: number; live: boolean };
/** A move, resize or add in progress: `rect` is where the widget would land; `kind` is set for a new widget. */
type Preview = { uid: string; mode: Mode; rect: Rect; from?: Rect; kind?: WidgetKindId };
/** The uid a widget dragged in from the gallery has until it is added. */
const NEW_UID = "new-widget";
const rectOfPlacement = (placement: Placement): Rect => ({ x: placement.column, y: placement.row, w: placement.columns, h: placement.rows });
const placementOf = (id: string, rect: Rect): Placement => ({ id, column: rect.x, row: rect.y, columns: rect.w, rows: rect.h });
const sameRect = (a: Rect, b: Rect) => a.x === b.x && a.y === b.y && a.w === b.w && a.h === b.h;
type PointerHandlers = { onPointerDown: (event: ReactPointerEvent<HTMLElement>) => void; onPointerMove: (event: ReactPointerEvent<HTMLElement>) => void; onPointerUp: (event: ReactPointerEvent<HTMLElement>) => void; onPointerCancel: () => void };

function Gallery({ entries, name, preview, onAdd, onClose, target, drag, dragging, t, language }: { entries: readonly HomeEntry[]; name: (entry: HomeEntry) => string; preview: (kind: WidgetKind) => WidgetView; onAdd: (id: WidgetKindId, replace?: string) => void; onClose: () => void; target: Spot | null; drag: (id: WidgetKindId) => PointerHandlers; dragging: boolean; t: Translate; language: string }) {
  const full = entries.length >= MAX_WIDGETS;
  const [replace, setReplace] = useState<string>(full ? entries.at(-1)?.uid ?? "" : "");
  const panelRef = useRef<HTMLElement | null>(null);
  useEffect(() => { panelRef.current?.querySelector<HTMLElement>("button, select")?.focus(); }, []);
  useEffect(() => {
    const close = (event: KeyboardEvent) => { if (event.key === "Escape" && panelRef.current?.contains(document.activeElement)) { event.stopPropagation(); onClose(); } };
    document.addEventListener("keydown", close);
    return () => document.removeEventListener("keydown", close);
  }, [onClose]);
  const others = full && replace ? entries.filter((entry) => entry.uid !== replace) : entries;
  const blocked = (kind: WidgetKind) => {
    const why = cannotAdd(others, kind.id);
    return why === "copies" ? t(`Up to ${MAX_COPIES} of one kind`, `同じ種類は ${MAX_COPIES} つまで`) : why === "full" ? t(`Home is full (${MAX_WIDGETS})`, `Home は ${MAX_WIDGETS} 個で満杯です`) : undefined;
  };
  return <section ref={panelRef} className="nh-add-panel nh-gallery" data-dragging={dragging || undefined} aria-label={t("Add a widget", "ウィジェットを足す")}>
    <header><h2>{t("Add a widget", "ウィジェットを足す")}</h2>
      <p className="nh-note">{full ? "" : target
        ? t(`Add puts it at column ${target.x + 1}, row ${target.y + 1}.`, `「足す」で ${target.x + 1} 列目・${target.y + 1} 行目に置きます。`)
        : t("Drag one onto Home to place it, or press Add for the first free space.", "Home へドラッグして好きな場所に置くか、「足す」で最初の空きに置きます。")}</p>
      <button type="button" className="secondary" onClick={onClose}>{t("Close", "閉じる")}</button></header>
    {full && <label className="nh-chooser"><span>{t(`Home is full (${MAX_WIDGETS}). Replace`, `Home は ${MAX_WIDGETS} 個で満杯です。入れ替える相手`)}</span>
      <select value={replace} onChange={(event) => setReplace(event.target.value)}>
        {entries.map((entry) => <option key={entry.uid} value={entry.uid}>{name(entry)}</option>)}
      </select></label>}
    {FAMILIES.map((family) => {
      const kinds = WIDGET_KINDS.filter((kind) => kind.family === family.id);
      const headingId = `nh-gallery-${family.id}`;
      return <section key={family.id} className="nh-gallery-family" aria-labelledby={headingId}>
        <h3 id={headingId}>{kindText(family.name, language)}</h3>
        <ul className="nh-gallery-list">{kinds.map((kind) => {
          const why = blocked(kind);
          const kindName = kindText(kind.name, language);
          const handlers = drag(kind.id);
          // A press on the card (not its buttons) drags a new widget onto the board; replacing keeps the old way.
          return <li key={kind.id} className="nh-gallery-item" data-draggable={!why && !full || undefined} {...(!why && !full ? {
            ...handlers,
            onPointerDown: (event: ReactPointerEvent<HTMLElement>) => { if (!(event.target as HTMLElement).closest("button, select")) handlers.onPointerDown(event); },
          } : {})}>
            <div className="nh-gallery-preview" inert style={{ "--nh-w": kind.size.w, "--nh-h": kind.size.h } as CSSProperties}>
              <WidgetFrame id={`gallery-${kind.id}`} name={kindName} icon={kind.icon} cells={kind.size} {...preview(kind)} />
            </div>
            <div className="nh-gallery-text">
              <strong>{kindName}</strong>
              <p>{kindText(kind.description, language)}</p>
              <span className="nh-gallery-add">
                <button type="button" className="secondary" disabled={!!why} aria-label={t(`Add ${kindName}`, `${kindName}を足す`)} onClick={() => onAdd(kind.id, full && replace ? replace : undefined)}>{t("Add", "足す")}</button>
                {why && <small className="nh-note">{why}</small>}
              </span>
            </div>
          </li>;
        })}</ul>
      </section>;
    })}
  </section>;
}

function MovedNotice({ serverURL, t }: { serverURL: string; t: Translate }) {
  const [moved, setMoved] = useState<string[]>(() => { try { const value = JSON.parse(window.localStorage.getItem(movedKey(serverURL)) || "[]"); return Array.isArray(value) ? value : []; } catch { return []; } });
  if (!moved.length) return null;
  const where: Record<string, string> = {
    conversation: t("agent runs, tool history and task links are in each conversation", "エージェントの実行・ツールの履歴・タスクのつながりは各会話に"),
    workPane: t("the project file tree is in the work pane", "プロジェクトのファイルは作業ペインに"),
    settings: t("plugins and skills are in Settings", "プラグインとスキルは設定に"),
  };
  return <p className="nh-moved" role="status">
    {t("Some widgets you had moved off Home: ", "Home から移ったウィジェットがあります：")}{moved.map((item) => where[item]).filter(Boolean).join(t("; ", "、"))}{t(".", "移りました。")}
    <button type="button" className="secondary" onClick={() => { try { window.localStorage.removeItem(movedKey(serverURL)); } catch {  } setMoved([]); }}>{t("OK", "分かった")}</button>
  </p>;
}

function scopedData(data: NextHomeInput, path: string): NextHomeInput {
  const key = projectKey(path);
  const folder = (session: { id: string; cwd: string }) => projectKey(data.sessionProjects?.[session.id] || session.cwd || "");
  const sessions = data.sessions.filter((session) => folder(session) === key);
  const ids = new Set(sessions.map((session) => session.id));
  return {
    ...data, sessions,
    projects: data.projects.filter((project) => projectKey(project.path) === key),
    approvals: data.approvals.filter((approval) => ids.has(approval.session)),
    questions: data.questions?.filter((question) => ids.has(question.session)),
    runs: data.runs.filter((run) => ids.has(run.SessionID) || (!!run.CWD && projectKey(run.CWD) === key)),
    notices: data.notices.filter((notice) => ids.has(notice.session)),
  };
}


export default function NextHome({ serverURL, data: allData, actions, top, firstRun, scope, header }: NextHomeProps) {
  const base = scope ? scopedData(allData, scope.path) : allData;
  const { t, language } = useI18n();
  const [ref, board] = useBoardSize();
  const gridRef = useRef<HTMLDivElement | null>(null);
  const [now, setNow] = useState(() => Date.now());
  const [openMore, setOpenMore] = useState<string | null>(null);
  const [chosenProject] = useState(readChangesProject);
  const changesProject = scope ? scope.path : changesProjectFor(chosenProject, base.projects, base.sessions, base.sessionProjects);
  const [refreshKey, setRefreshKey] = useState(0);
  const [entries, saveEntries] = useHomeEntries(serverURL, !!scope);
  const [editing, setEditing] = useState(false);
  /** Whether the row under the board was there when editing began; it stays as it was until Done, so the board never changes rows mid-edit. */
  const [editFoot, setEditFoot] = useState(false);
  const [adding, setAdding] = useState(false);
  const [undo, setUndo] = useState<{ entry: HomeEntry; index: number } | null>(null);
  const [resetFrom, setResetFrom] = useState<HomeEntry[] | null>(null);
  const [preview, setPreview] = useState<Preview | null>(null);
  /** The card whose menu is open, and where it opened (px inside the board). */
  const [cardMenu, setCardMenu] = useState<{ uid: string; x: number; y: number } | null>(null);
  const [target, setTarget] = useState<Spot | null>(null);
  /** After a widget moves to or from the shelf, focus follows it (the control just pressed is gone). */
  const pendingFocus = useRef<string | null>(null);
  useEffect(() => {
    const selector = pendingFocus.current;
    if (!selector) return;
    pendingFocus.current = null;
    document.querySelector<HTMLElement>(selector)?.focus();
  });
  const gesture = useRef<Gesture | null>(null);
  const [announcement, setAnnouncement] = useState("");
  useEffect(() => { const timer = window.setInterval(() => setNow(Date.now()), 30_000); return () => window.clearInterval(timer); }, []);
  useEffect(() => { if (!undo) return; const timer = window.setTimeout(() => setUndo(null), UNDO_MS); return () => window.clearTimeout(timer); }, [undo]);
  useEffect(() => { if (!resetFrom) return; const timer = window.setTimeout(() => setResetFrom(null), UNDO_MS); return () => window.clearTimeout(timer); }, [resetFrom]);
  useEffect(() => { if (!editing) { setPreview(null); setTarget(null); gesture.current = null; } }, [editing]);
  // Escape drops a move or resize in progress; the widget stays where it was.
  useEffect(() => {
    if (!preview) return;
    const cancel = (event: KeyboardEvent) => { if (event.key === "Escape") { gesture.current = null; setPreview(null); } };
    document.addEventListener("keydown", cancel);
    return () => document.removeEventListener("keydown", cancel);
  }, [preview]);

  const server = serverURL.replace(/\/+$/, "");
  /** The project an entry chose for itself ("" = Home default). */
  const ownProject = (entry: HomeEntry) => scope || !PROJECT_KINDS.has(entry.kind) ? "" : entry.settings?.project || "";
  const projectOf = (entry: HomeEntry) => ownProject(entry) || changesProject;

  const gitPaths = uniqueByFolder([changesProject, ...entries.map(ownProject), ...uniqueByFolder(base.projects).map((project) => project.path)]
    .filter(Boolean).map((path) => ({ path }))).map((item) => item.path);
  const linesFor = [...entries.filter((entry) => LINE_KINDS.has(entry.kind)).map(projectOf), ...(adding ? [changesProject] : [])].filter(Boolean);
  const git = useGitSummaries(gitPaths, refreshKey, linesFor);
  const gitFor = (path: string): GitSummary => path ? git[projectKey(path)] ?? { state: "loading" } : { state: "not-git" };
  const githubPaths = [...entries.filter((entry) => GITHUB_KINDS.has(entry.kind)).map(projectOf), ...(adding ? [changesProject] : [])].filter(Boolean);
  const githubSummaries = useGithubSummaries(githubPaths, refreshKey);
  const githubFor = (path: string): GithubSummary => path ? githubSummaries[projectKey(path)] ?? { state: "loading" } : { state: "none" };

  const scopedFor = (own: string) => own ? scopedData(allData, own) : base;
  const feeds = useFeeds((current) => {
    const contextFor = (own: string) => feedContextFor({ sessions: scopedFor(own).sessions, project: own || changesProject, feeds: current });
    const paths = entries.flatMap((entry) => feedPathsFor(entry.kind, contextFor(ownProject(entry))));
    if (adding) for (const kind of WIDGET_KINDS) paths.push(...feedPathsFor(kind.id, contextFor("")));
    return paths;
  }, refreshKey);

  const scopeProject = scope ? base.projects.find((project) => projectKey(project.path) === projectKey(scope.path)) : undefined;
  const titles = scope ? { title: scopeProject?.name || folderName(scope.path), description: scope.path } : {};
  const dataFor = (own: string, current: Feeds): NextHomeData => {
    const project = own || changesProject;
    return { ...scopedFor(own), ...titles, now, git, gitFor, github: githubFor(project), githubFor, feeds: current, project, changesProject, server };
  };
  const projectName = (path: string) => allData.projects.find((project) => projectKey(project.path) === projectKey(path))?.name || folderName(path);

  const refresh = () => { setRefreshKey((value) => value + 1); actions.refresh(); };
  const fullActions: NextHomeActions = {
    ...actions,
    refresh,
    openProjectGit: actions.openProjectGit ?? (actions.openProject ? (path) => actions.openProject?.(path) : undefined),
  };
  const actionsFor = (entry: HomeEntry): NextHomeActions => ({
    ...fullActions,
    chooseProject: !scope && PROJECT_KINDS.has(entry.kind) ? (path) => saveEntries(setEntryProject(entries, entry.uid, path)) : undefined,
  });

  const boardColumns = gridColumns(board.width);
  const held = entries.filter((entry) => entry.held);
  // On a one-column board, kinds that forbid a 1-column tall shape stay one row high. Shelved widgets are not on the board.
  const items: GridItem[] = entries.flatMap((entry) => {
    const kind = widgetKind(entry.kind);
    if (!kind || entry.held) return [];
    const max = kind.noNarrowTall && boardColumns === 1 ? { w: kind.max.w, h: 1 } : kind.max;
    return [{ id: entry.uid, size: entryCells(entry), min: kind.min, max, at: entry.x !== undefined && entry.y !== undefined ? { x: entry.x, y: entry.y } : undefined }];
  });
  /** The board as saved. A move, resize or add in progress is drawn on top of it with pushAside. */
  // The row under the board (shelf and notices). Edit mode keeps the rows the board had when it began, so entering edit mode
  // never moves a widget and a first shelved widget or an undo notice never takes a row mid-edit (the row floats instead).
  const footShown = held.length > 0 || !!undo || !!resetFrom;
  // The row under the board is --cc-row-h tall (44px on narrow windows), so the layout reserves what is really drawn.
  const rowStyle = ref.current?.ownerDocument.defaultView?.getComputedStyle(ref.current);
  const footHeight = (rowStyle && parseFloat(rowStyle.getPropertyValue("--cc-row-h"))) || OVERFLOW_ROW_HEIGHT;
  const saved = layoutGrid(items, board.width, board.height, undefined, editing ? (editFoot ? "always" : "never") : footShown ? "always" : "auto", footHeight);
  const footReserved = editing ? editFoot : footShown || saved.overflow.length > 0;
  const savedRects = new Map(saved.placements.map((placement) => [placement.id, rectOfPlacement(placement)]));
  const pushed = preview ? pushAside(savedRects, preview.uid, preview.rect, saved.columns, saved.rows, preview.from) : null;
  const entryOrder = (id: string) => { const index = entries.findIndex((entry) => entry.uid === id); return index < 0 ? entries.length : index; };
  const layout: GridLayout = pushed && preview ? {
    columns: saved.columns, rows: saved.rows,
    placements: [...pushed.rects].map(([id, rect]) => placementOf(id, rect)).sort((a, b) => entryOrder(a.id) - entryOrder(b.id)),
    overflow: saved.overflow.filter((id) => id !== preview.uid),
  } : saved;
  /** The holding shelf: widgets the user put there, then ones the window has no room for; `incoming` would be pushed there by the drag. */
  // A widget dragged off the shelf stays listed (dimmed) so the element holding the pointer is not unmounted mid-drag.
  const shelf = [...held.map((entry) => entry.uid), ...saved.overflow];
  const incoming = pushed?.shelved ?? [];
  const kindName = (id: WidgetKindId) => kindText(widgetKind(id)!.name, language);
  const byUid = (uid: string) => entries.find((entry) => entry.uid === uid);

  /** `list`: the entries to number copies against (a just-added widget is not in `entries` yet). */
  const name = (entry: HomeEntry, list: readonly HomeEntry[] = entries) => {
    const own = ownProject(entry);
    const label = own ? `${kindName(entry.kind)} · ${projectName(own)}` : kindName(entry.kind);
    const same = list.filter((other) => other.kind === entry.kind && ownProject(other) === own);
    const at = same.findIndex((other) => other.uid === entry.uid);
    return same.length > 1 && at >= 0 ? `${label} (${at + 1})` : label;
  };
  const viewOf = (entry: HomeEntry, cells: Cells) => widgetView(entry.kind, { cells, data: dataFor(ownProject(entry), feeds), actions: actionsFor(entry), t, language });
  const gridStyle = { "--nh-columns": layout.columns, "--nh-rows": layout.rows } as CSSProperties;

  const nameOf = (list: readonly HomeEntry[], uid: string) => { const entry = list.find((item) => item.uid === uid); return entry ? name(entry, list) : ""; };
  /** Saves `uid` at `rect` with everything it lands on pushed aside (or onto the shelf), and says what moved. */
  const commit = (list: HomeEntry[], uid: string, rect: Rect, mode: Mode | "add", from?: Rect, base: ReadonlyMap<string, Rect> = savedRects): string => {
    const entry = list.find((item) => item.uid === uid);
    if (!entry) return "";
    const result = pushAside(base, uid, rect, saved.columns, saved.rows, from);
    saveEntries(arrangeEntries(list, [...result.rects].map(([id, spot]) => placementOf(id, spot)), result.shelved));
    const at = result.rects.get(uid) ?? rect;
    const label = name(entry, list);
    const what = mode === "add"
      ? t(`${label} was added at column ${at.x + 1}, row ${at.y + 1}.`, `${label}を ${at.x + 1} 列目・${at.y + 1} 行目に足しました。`)
      : mode === "move"
        ? t(`${label} is at column ${at.x + 1}, row ${at.y + 1}.`, `${label}を ${at.x + 1} 列目・${at.y + 1} 行目に動かしました。`)
        : t(`${label} is ${at.w} by ${at.h}.`, `${label}の大きさは ${at.w}×${at.h} です。`);
    const swapped = result.swapped ? t(` Swapped with ${nameOf(list, result.swapped)}.`, ` ${nameOf(list, result.swapped)}と入れ替えました。`) : "";
    const names = result.shelved.map((id) => nameOf(list, id));
    const shelved = names.length ? t(` ${names.join(", ")} moved to the holding area.`, ` ${names.join("、")}を置き場へ移しました。`) : "";
    setAnnouncement(what + swapped + shelved);
    return what + swapped + shelved;
  };
  const stepKey = (entry: HomeEntry, kind: WidgetKind, mode: Mode) => (event: ReactKeyboardEvent<HTMLButtonElement>) => {
    if (event.key === "Delete") { event.preventDefault(); remove(entry.uid); return; }
    const arrow = ARROWS[event.key];
    const from = savedRects.get(entry.uid);
    if (!arrow || !from) return;
    event.preventDefault();
    const step: Mode = mode === "move" && event.shiftKey ? "se" : mode;
    const next = transformRect(step, from, arrow[0], arrow[1], kind, saved.columns, saved.rows);
    if (!sameRect(next, from)) commit(entries, entry.uid, next, step, step === "move" ? from : undefined);
  };
  /** Starts a move, a corner resize, a drag off the shelf or out of the gallery; nothing changes until the pointer travels. */
  const begin = (uid: string, mode: Mode, event: ReactPointerEvent<HTMLElement>, source: Source = "board", newKind?: WidgetKindId) => {
    if (event.button !== 0 || (source !== "gallery" && !editing)) return;
    const box = gridRef.current?.getBoundingClientRect();
    const entry = byUid(uid);
    const kindId = newKind ?? entry?.kind;
    const kind = kindId && widgetKind(kindId);
    if (!box || !kind || !kindId) return;
    const from = source === "board" ? savedRects.get(uid) : undefined;
    if (source === "board" && !from) return;
    if (mode !== "move") { event.preventDefault(); event.stopPropagation(); }
    gesture.current = {
      uid, mode, source, kind: kindId, from, size: from ? { w: from.w, h: from.h } : clampToKind(kind, entry ? entryCells(entry) : kind.size, saved.columns),
      startX: event.clientX, startY: event.clientY, left: box.left, top: box.top, pointer: event.pointerId, live: mode !== "move",
      pitchX: (box.width + GRID_GAP) / Math.max(1, saved.columns), pitchY: (box.height + GRID_GAP) / Math.max(1, saved.rows),
    };
    setCardMenu(null);
    try { event.currentTarget.setPointerCapture(event.pointerId); } catch { /* the pointer may already be gone */ }
  };
  const track = (event: ReactPointerEvent<HTMLElement>) => {
    const now = gesture.current;
    if (!now || now.pointer !== event.pointerId) return;
    const dxPx = event.clientX - now.startX, dyPx = event.clientY - now.startY;
    if (!now.live) {
      if (Math.hypot(dxPx, dyPx) < MOVE_SLOP) return;
      now.live = true;
    }
    const kind = widgetKind(now.kind);
    if (!kind) return;
    let next: Rect | null;
    if (now.from) next = transformRect(now.mode, now.from, Math.round(dxPx / now.pitchX), Math.round(dyPx / now.pitchY), kind, saved.columns, saved.rows);
    else {
      // From the shelf or the gallery the widget follows the pointer, centred on the cell under it, while it is over the board.
      const column = Math.floor((event.clientX - now.left) / now.pitchX), row = Math.floor((event.clientY - now.top) / now.pitchY);
      // Over the gallery sheet (a strip while dragging) means "not on the board": releasing there cancels.
      const sheet = (event.currentTarget as HTMLElement).closest(".nh-gallery")?.getBoundingClientRect();
      const onSheet = !!sheet && event.clientX >= sheet.left && event.clientX <= sheet.right && event.clientY >= sheet.top && event.clientY <= sheet.bottom;
      const over = !onSheet && column >= 0 && row >= 0 && column < saved.columns && row < saved.rows;
      const { w, h } = now.size;
      next = over ? {
        w, h,
        x: Math.max(0, Math.min(saved.columns - w, column - Math.floor((w - 1) / 2))),
        y: Math.max(0, Math.min(Math.max(0, saved.rows - h), row - Math.floor((h - 1) / 2))),
      } : null;
    }
    if (!next) { if (preview) setPreview(null); return; }
    if (preview && preview.uid === now.uid && sameRect(preview.rect, next)) return;
    setPreview({ uid: now.uid, mode: now.mode, rect: next, from: now.mode === "move" ? now.from : undefined, kind: now.source === "gallery" ? now.kind : undefined });
  };
  const finish = (event: ReactPointerEvent<HTMLElement>) => {
    const now = gesture.current;
    if (!now || now.pointer !== event.pointerId) return;
    gesture.current = null;
    try { event.currentTarget.releasePointerCapture(event.pointerId); } catch { /* already released */ }
    const shown = preview;
    setPreview(null);
    if (!now.live || !shown || shown.uid !== now.uid) return;
    if (now.source === "gallery") addAt(now.kind, shown.rect);
    else commit(entries, now.uid, shown.rect, now.mode, shown.from);
  };
  const abandon = () => { if (gesture.current) { gesture.current = null; setPreview(null); } };
  const pointerHandlers = (uid: string, mode: Mode, source: Source = "board", newKind?: WidgetKindId): PointerHandlers => ({
    onPointerDown: (event) => begin(uid, mode, event, source, newKind),
    onPointerMove: track, onPointerUp: finish, onPointerCancel: abandon,
  });
  /** The free spot whose top-left is `at`, as large as the kind's default size allows; undefined when not even the minimum fits. */
  const fitAt = (at: Spot, kind: WidgetKind): Rect | undefined => {
    const size = clampToKind(kind, kind.size, saved.columns);
    const min = clampToKind(kind, kind.min, saved.columns);
    for (let h = size.h; h >= min.h; h--) {
      for (let w = size.w; w >= min.w; w--) {
        const spot = nearestFree(savedRects.values(), { w, h }, saved.columns, saved.rows, at);
        if (spot && spot.x === at.x && spot.y === at.y) return spot;
      }
    }
    return undefined;
  };
  /** Adds a kind at `rect` (dragged), at `at` (the + on an empty cell) or in the first free space; with no space it goes on the shelf. */
  const addAt = (id: WidgetKindId, rect?: Rect, at?: Spot) => {
    const kind = widgetKind(id);
    const next = addEntry(entries, id);
    if (!kind || next.length === entries.length) return;
    const added = next[next.length - 1];
    setAdding(false);
    setTarget(null);
    const size = clampToKind(kind, kind.size, saved.columns);
    const min = clampToKind(kind, kind.min, saved.columns);
    const spot = rect
      ?? (at && (fitAt(at, kind) ?? { ...size, x: Math.max(0, Math.min(at.x, saved.columns - size.w)), y: Math.max(0, Math.min(at.y, saved.rows - size.h)) }))
      ?? nearestFree(savedRects.values(), size, saved.columns, saved.rows)
      ?? nearestFree(savedRects.values(), min, saved.columns, saved.rows);
    if (!spot) {
      saveEntries(holdEntry(next, added.uid));
      setAnnouncement(t(`${kindName(id)} was added to the holding area; the board has no free space.`, `盤面に空きがないため、${kindName(id)}を置き場に足しました。`));
      return;
    }
    commit(next, added.uid, spot, "add");
  };
  const hold = (uid: string) => {
    const entry = byUid(uid);
    if (!entry) return;
    saveEntries(holdEntry(entries, uid));
    pendingFocus.current = `.nh-shelf-item[data-uid="${CSS.escape(uid)}"] button`;
    setAnnouncement(t(`${name(entry)} is in the holding area.`, `${name(entry)}を置き場へ移しました。`));
  };
  const putBack = (uid: string) => {
    const entry = byUid(uid);
    const kind = entry && widgetKind(entry.kind);
    if (!entry || !kind) return;
    const spot = nearestFree(savedRects.values(), clampToKind(kind, entryCells(entry), saved.columns), saved.columns, saved.rows)
      ?? nearestFree(savedRects.values(), clampToKind(kind, kind.min, saved.columns), saved.columns, saved.rows);
    if (!spot) {
      setAnnouncement(t(`No room to put ${name(entry)} back. Move a widget to the holding area or drag ${name(entry)} onto one.`, `${name(entry)}を戻す空きがありません。ほかのウィジェットを置き場へ移すか、${name(entry)}をドラッグして押しのけます。`));
      return;
    }
    pendingFocus.current = moveButton(uid);
    commit(entries, uid, spot, "move");
  };
  const remove = (uid: string) => {
    const result = removeEntry(entries, uid);
    saveEntries(result.entries);
    if (result.removed) { setUndo(result.removed); pendingFocus.current = ".nh-undo button"; }
  };
  const duplicate = (uid: string) => {
    const source = byUid(uid);
    const next = duplicateEntry(entries, uid);
    if (!source || next.length === entries.length) return;
    saveEntries(next);
    setAnnouncement(t(`A copy of ${name(source)} was added after it.`, `${name(source)}の複製をすぐ後ろに足しました。`));
  };
  /** Right-click, long press or the context-menu key on a card: the actions that do not need a place on every card. */
  const openCardMenu = (uid: string, event: ReactMouseEvent<HTMLElement>) => {
    event.preventDefault();
    abandon();
    const box = gridRef.current?.getBoundingClientRect();
    const card = event.currentTarget.getBoundingClientRect();
    if (!box) return;
    const inside = event.clientX > 0 || event.clientY > 0;
    setCardMenu({ uid, x: (inside ? event.clientX : card.left + CARD_MENU_INSET) - box.left, y: (inside ? event.clientY : card.top + CARD_MENU_INSET) - box.top });
  };
  const cardMenuList = (() => {
    const entry = editing && cardMenu ? byUid(cardMenu.uid) : undefined;
    if (!cardMenu || !entry) return null;
    const why = cannotAdd(entries, entry.kind);
    return <MenuList key={entry.uid} label={t(`Actions for ${name(entry)}`, `${name(entry)}の操作`)}
      style={{ right: "auto", left: `min(${Math.round(cardMenu.x)}px, 100% - 15rem)`, top: `min(${Math.round(cardMenu.y)}px, 100% - 9rem)`, width: "15rem" }}
      onClose={(returnFocus) => { setCardMenu(null); if (returnFocus) gridRef.current?.querySelector<HTMLElement>(moveButton(entry.uid))?.focus(); }}
      items={[
        { id: "duplicate", disabled: !!why, onSelect: () => duplicate(entry.uid), label: why === "copies" ? t(`Duplicate (up to ${MAX_COPIES} of one kind)`, `複製（同じ種類は ${MAX_COPIES} つまで）`) : why === "full" ? t(`Duplicate (Home is full, ${MAX_WIDGETS})`, `複製（Home は ${MAX_WIDGETS} 個で満杯）`) : t("Duplicate", "複製") },
        { id: "hold", onSelect: () => hold(entry.uid), label: t("Move to the holding area", "置き場へ移す") },
        { id: "remove", onSelect: () => remove(entry.uid), label: t("Remove", "外す") },
      ]} />;
  })();
  const projectChoices = uniqueByFolder(allData.projects).map((project) => ({ path: project.path, name: project.name || folderName(project.path) }));
  const add = (id: WidgetKindId, replace?: string) => {
    if (!replace) { addAt(id, undefined, target ?? undefined); return; }
    const replaced = byUid(replace);
    const kind = widgetKind(id);
    const next = addEntry(entries, id, replace);
    const added = next.find((entry) => !entries.some((old) => old.uid === entry.uid));
    setAdding(false);
    setTarget(null);
    if (!replaced || !kind || !added) return;
    const said = t(`${kindName(id)} replaced ${name(replaced)}.`, `${name(replaced)}を${kindName(id)}に入れ替えました。`);
    // The new widget takes the old one's place: its cell on the board (others move aside, nobody shrinks), or the shelf.
    const others = new Map(savedRects);
    others.delete(replace);
    const old = savedRects.get(replace);
    const size = clampToKind(kind, kind.size, saved.columns);
    const spot = old
      ? { ...size, x: Math.max(0, Math.min(old.x, saved.columns - size.w)), y: Math.max(0, Math.min(old.y, saved.rows - size.h)) }
      : replaced.held ? undefined
        : nearestFree(others.values(), size, saved.columns, saved.rows) ?? nearestFree(others.values(), clampToKind(kind, kind.min, saved.columns), saved.columns, saved.rows);
    if (!spot) { saveEntries(holdEntry(next, added.uid)); setAnnouncement(`${said} ${t("It is in the holding area.", "置き場にあります。")}`); return; }
    setAnnouncement(`${said} ${commit(next, added.uid, spot, "add", undefined, others)}`);
  };
  const startEditing = (withGallery: boolean) => {
    setEditFoot(footReserved);
    setEditing(true);
    setAdding(withGallery);
    if (!withGallery) pendingFocus.current = ".nh-edit-done";
  };
  const stopEditing = () => { setEditing(false); setCardMenu(null); setAdding(false); pendingFocus.current = ".nh-menu-trigger"; };
  const closeGallery = () => { setAdding(false); setTarget(null); };
  const galleryPreview = (kind: WidgetKind) => widgetView(kind.id, { cells: kind.size, data: dataFor("", feeds), actions: fullActions, t, language });
  const menu = <HomeMenu t={t} items={[
    { id: "edit", label: editing ? t("Finish editing", "編集を終える") : t("Edit Home", "Home を編集"), onSelect: () => { if (editing) stopEditing(); else startEditing(false); } },
    { id: "add", label: t("Add widget", "ウィジェットを足す"), onSelect: () => startEditing(true) },
    { id: "refresh", label: t("Refresh Home", "ホームを更新"), onSelect: refresh },
    { id: "reset", label: t("Reset to the default layout", "初期の配置に戻す"), onSelect: () => { setResetFrom(entries); setUndo(null); saveEntries(scope ? projectEntries() : defaultEntries()); setAnnouncement(t("Home is back to the default layout.", "Home を初期の配置に戻しました。")); } },
  ]} />;
  if (firstRun) return <div className="nh-home">{header}{top}{firstRun}</div>;
  const ghostKind = preview?.kind && widgetKind(preview.kind);
  const shelfItems = [...shelf, ...incoming];
  const shelfNav = shelfItems.length > 0 && <nav className="nh-more" aria-label={t("Holding area", "置き場")}>
        {editing && <span className="nh-shelf-label">{t("Holding area", "置き場")}</span>}
        <ul>{shelfItems.map((uid) => {
          const entry = byUid(uid);
          const kind = entry && widgetKind(entry.kind);
          if (!entry || !kind) return null;
          const view = viewOf(entry, clampToKind(kind, { w: 2, h: 1 }));
          const answer = view.answer !== undefined && view.state !== "loading" && <strong aria-label={view.answerLabel}>{view.answer}</strong>;
          if (editing) {
            const coming = incoming.includes(uid);
            const handlers = pointerHandlers(uid, "move", "shelf");
            return <li key={uid} className="nh-shelf-item" data-uid={uid} data-incoming={coming || undefined} data-moving={preview?.uid === uid || undefined}
              {...(coming ? {} : { ...handlers, onPointerDown: (event: ReactPointerEvent<HTMLElement>) => { if (!(event.target as HTMLElement).closest("button")) handlers.onPointerDown(event); } })}>
              <span>{name(entry)}</span>{answer}
              {coming ? <small className="nh-note">{t("Moves here", "ここへ移ります")}</small>
                : <button type="button" className="secondary nh-edit-icon" aria-label={t(`Put ${name(entry)} back on Home`, `${name(entry)}を盤面に戻す`)} title={t("Put back", "戻す")} onClick={() => putBack(uid)}><ArrowUpFromLine size={14} aria-hidden="true" /></button>}
            </li>;
          }
          return <li key={uid}>
            <button type="button" aria-expanded={openMore === uid} aria-controls={`nh-more-${uid}`} onClick={() => setOpenMore((current) => current === uid ? null : uid)}>
              <span>{name(entry)}</span>{answer}
            </button>
          </li>;
        })}</ul>
        {!editing && openMore && shelf.includes(openMore) && (() => {
          const entry = byUid(openMore);
          const kind = entry && widgetKind(entry.kind);
          if (!entry || !kind) return null;
          const own = ownProject(entry);
          const cells = clampToKind(kind, { w: 4, h: 2 });
          const view = viewOf(entry, cells);
          return <div className="nh-more-panel" id={`nh-more-${openMore}`}>
            <WidgetFrame id={`more-${openMore}`} name={kindName(entry.kind)} icon={kind.icon} cells={cells} {...view} detail={view.detail ?? (own ? projectName(own) : undefined)} />
          </div>;
        })()}
  </nav>;
  const notices = <>
      {resetFrom && <p className="nh-undo" role="status">{t("Home is back to the default layout.", "Home を初期の配置に戻しました。")}
        <button type="button" className="secondary" onClick={() => { saveEntries(resetFrom); setResetFrom(null); }}>{t("Undo", "元に戻す")}</button></p>}
      {undo && <p className="nh-undo" role="status">{t(`${name(undo.entry)} was removed.`, `${name(undo.entry)}を外しました。`)}
        <button type="button" className="secondary" onClick={() => { saveEntries(restoreEntry(entries, undo)); setUndo(null); }}>{t("Undo", "元に戻す")}</button></p>}
  </>;
  return <div className="nh-home" data-editing={editing || undefined} data-gallery-drag={preview?.kind ? "" : undefined}>
    {!header && <h1 className="sr-only">{t("Home", "ホーム")}</h1>}
    {header}
    {top}
    {!scope && <MovedNotice key={serverURL} serverURL={serverURL} t={t} />}
    <div className="nh-stage" ref={ref}>
    <div className="nh-board" ref={gridRef} style={gridStyle} data-has-more={shelfItems.length ? "" : undefined}>
      {!editing && menu}
      {/* Edit mode keeps the board exactly as it was: its controls take the menu's corner instead of a row of their own. */}
      {editing && <div className="nh-edit-tools" role="group" aria-label={t("Editing Home", "Home を編集中")} aria-describedby="nh-edit-hint">
        <button type="button" className="nh-edit-add" aria-label={t("Add widget", "ウィジェットを足す")} title={t("Add widget", "ウィジェットを足す")} aria-expanded={adding}
          onClick={() => { setTarget(null); setAdding((value) => !value); }}><Plus size={16} aria-hidden="true" /></button>
        <button type="button" className="nh-edit-done" aria-label={t("Done editing", "編集を終える")} title={t("Done", "完了")} onClick={stopEditing}><Check size={16} aria-hidden="true" /></button>
      </div>}
      {editing && <p id="nh-edit-hint" className="sr-only">{t("Drag a widget to move it, or drag one of its corners to resize it; with the keyboard, the arrow keys move it, Shift with the arrow keys resizes it and Delete removes it. Right-click, or the context-menu key, offers Duplicate and the holding area. Widgets in the way move aside.", "ウィジェットをつかんで動かし、角をつかんで大きさを変えます。キーボードでは矢印キーで動き、Shift と矢印キーで大きさが変わり、Delete で外れます。右クリックかメニューキーで、複製と置き場への移動ができます。重なる相手はよけます。")}{entries.length >= MAX_WIDGETS && t(` Home is full (${MAX_WIDGETS}); remove one to add or duplicate.`, ` Home は ${MAX_WIDGETS} 個で満杯です。足す・複製するには 1 つ外します。`)}</p>}
      {board.width > 0 && layout.placements.map((placement) => {
        const uid = placement.id;
        const area = { gridColumn: `${placement.column + 1} / span ${placement.columns}`, gridRow: `${placement.row + 1} / span ${placement.rows}` };
        if (uid === NEW_UID && ghostKind) return <div key={uid} className="nh-ghost" style={area} aria-hidden="true">
          <span>{kindText(ghostKind.name, language)}</span></div>;
        const index = entries.findIndex((entry) => entry.uid === uid);
        const entry = entries[index];
        const kind = entry && widgetKind(entry.kind);
        if (!entry || !kind) return null;
        const cells = { w: placement.columns, h: placement.rows };
        const view = viewOf(entry, cells);
        const own = ownProject(entry);
        const entryName = name(entry);
        const cardHandlers = editing ? pointerHandlers(uid, "move") : {};
        return <div key={uid} className="nh-cell" data-uid={uid} data-moving={preview?.uid === uid || undefined}
          data-pushed={pushed && preview?.uid !== uid && !sameRect(rectOfPlacement(placement), savedRects.get(uid) ?? rectOfPlacement(placement)) || undefined}
          data-under-menu={placement.row === 0 && placement.column + placement.columns === layout.columns || undefined}
          style={area}
          onContextMenu={editing ? (event) => openCardMenu(uid, event) : undefined}
          {...cardHandlers}
          onPointerDown={editing ? (event) => {
            // Presses on controls inside the card stay with those controls.
            if ((event.target as HTMLElement).closest("button:not(.nh-move), a, input, select, textarea, [contenteditable]")) return;
            begin(uid, "move", event);
          } : undefined}>
          <WidgetFrame id={uid} name={kindName(entry.kind)} icon={kind.icon} cells={cells} {...view} detail={view.detail ?? (own ? projectName(own) : undefined)}
            editing={editing} />
          {editing && <EditControls name={entryName} at={{ x: placement.column, y: placement.row }} size={cells}
            onMoveKey={stepKey(entry, kind, "move")} onRemove={() => remove(uid)} corner={(corner) => pointerHandlers(uid, corner)}
            project={!scope && PROJECT_KINDS.has(entry.kind) && projectChoices.length > 1 ? { value: own, projects: projectChoices, onChange: (path) => saveEntries(setEntryProject(entries, uid, path)) } : undefined}
            t={t} />}
        </div>;
      })}
      {/* Every free cell offers a +, always in view; the keyboard adds with the Add button, so these stay out of the tab order. */}
      {editing && !preview && !adding && entries.length < MAX_WIDGETS && freeCells(savedRects.values(), saved.columns, saved.rows).map((cell) => <button key={`${cell.x},${cell.y}`} type="button" className="nh-add-here" tabIndex={-1}
        style={{ gridColumn: cell.x + 1, gridRow: cell.y + 1 }}
        aria-label={t(`Add a widget at column ${cell.x + 1}, row ${cell.y + 1}`, `${cell.x + 1} 列目・${cell.y + 1} 行目にウィジェットを足す`)}
        title={t("Add a widget here", "ここにウィジェットを足す")}
        onClick={() => { setTarget(cell); setAdding(true); }}><Plus size={16} aria-hidden="true" /></button>)}
      {editing && <div className="nh-cells" aria-hidden="true">{Array.from({ length: layout.columns * layout.rows }, (_, index) => {
        const x = index % layout.columns, y = Math.floor(index / layout.columns);
        return <i key={index} data-covered={layout.placements.some((item) => x >= item.column && x < item.column + item.columns && y >= item.row && y < item.row + item.rows) || undefined} />;
      })}</div>}
      {cardMenuList}
    </div>
    <span className="sr-only" role="status">{announcement}</span>
    {(shelfItems.length > 0 || undo || resetFrom) && <div className="nh-foot" data-floating={footReserved ? undefined : ""}>
      {shelfNav}
      {notices}
    </div>}
    </div>
    {adding && <Gallery entries={entries} name={name} preview={galleryPreview} onAdd={add} onClose={closeGallery} target={target}
      drag={(id) => pointerHandlers(NEW_UID, "move", "gallery", id)} dragging={!!preview?.kind} t={t} language={language} />}
  </div>;
}
