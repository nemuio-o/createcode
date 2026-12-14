import { useEffect, useLayoutEffect, useRef, useState, type CSSProperties, type KeyboardEvent as ReactKeyboardEvent, type PointerEvent as ReactPointerEvent, type ReactNode } from "react";
import { Copy, Move, X } from "lucide-react";
import { useI18n } from "../../../i18n";
import { useFeeds, type Feeds } from "./feeds";
import { migrateOldLayout, oldLayoutKey } from "./migrateOldHome";
import { projectKey, uniqueByFolder, useGitSummaries, type GitSummary } from "./gitSummary";
import { useGithubSummaries, type GithubSummary } from "./githubSummary";
import { GRID_GAP, gridColumns, layoutGrid, MAX_WIDGETS, type Cells, type GridItem, type GridLayout } from "./gridLayout";
import { addEntry, cannotAdd, defaultEntries, duplicateEntry, entryCells, homeOrderKey, MAX_COPIES, parseEntries, pinEntries, PROJECT_KINDS, projectEntries, removeEntry, restoreEntry, serializeEntries, setEntryProject, type HomeEntry } from "./homeOrder";
import WidgetFrame from "./WidgetFrame";
import { HomeMenu } from "./HomeMenu";
import { CORNERS, transformRect, type Corner, type Mode, type Rect, type Spot } from "./editGeometry";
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

function EditStrip({ name, at, onMoveKey, onMoveStart, onRemove, duplicateBlocked, onDuplicate, project, t }: { name: string; at: Spot; onMoveKey: (event: ReactKeyboardEvent<HTMLButtonElement>) => void; onMoveStart: (event: ReactPointerEvent<HTMLButtonElement>) => void; onRemove: () => void; duplicateBlocked?: { text: string; shown: boolean }; onDuplicate: () => void; project?: ProjectChoice; t: Translate }) {
  return <div className="nh-edit-strip">
    <button type="button" className="secondary nh-edit-icon nh-move" data-gesture="move"
      aria-label={t(`Move ${name}, column ${at.x + 1}, row ${at.y + 1}`, `${name}を動かす（${at.x + 1} 列目・${at.y + 1} 行目）`)}
      title={t("Drag, or use the arrow keys, to move", "ドラッグか矢印キーで動かします")}
      onKeyDown={onMoveKey} onPointerDown={onMoveStart}><Move size={14} aria-hidden="true" /></button>
    {project && <label className="nh-edit-group nh-edit-project"><span>{t("Project", "プロジェクト")}</span>
      <select value={project.value} aria-label={t(`Project ${name} shows`, `${name}が見るプロジェクト`)} onChange={(event) => project.onChange(event.target.value)}>
        <option value="">{t("Home default", "Home の既定")}</option>
        {project.projects.map((item) => <option key={item.path} value={item.path}>{item.name}</option>)}
      </select></label>}
    <button type="button" className="secondary nh-edit-icon" aria-label={t(`Duplicate ${name}`, `${name}を複製`)} disabled={!!duplicateBlocked} title={duplicateBlocked?.text ?? t("Duplicate", "複製")} onClick={onDuplicate}><Copy size={14} aria-hidden="true" /></button>
    {duplicateBlocked?.shown && <span className="nh-note nh-edit-why">{duplicateBlocked.text}</span>}
    <button type="button" className="secondary nh-edit-icon nh-edit-remove" aria-label={t(`Remove ${name}`, `${name}を外す`)} title={t("Remove", "外す")} onClick={onRemove}><X size={14} aria-hidden="true" /></button>
  </div>;
}

const CORNER_NAMES: Record<Corner, [string, string]> = { nw: ["top-left", "左上"], ne: ["top-right", "右上"], sw: ["bottom-left", "左下"], se: ["bottom-right", "右下"] };
const ARROWS: Record<string, [number, number]> = { ArrowRight: [1, 0], ArrowLeft: [-1, 0], ArrowDown: [0, 1], ArrowUp: [0, -1] };
/** Pointer travel (px) before a press on a card turns into a move. */
const MOVE_SLOP = 4;

type Gesture = { uid: string; mode: Mode; from: Rect; startX: number; startY: number; pitchX: number; pitchY: number; pointer: number; live: boolean };

function Gallery({ entries, name, preview, onAdd, onClose, t, language }: { entries: readonly HomeEntry[]; name: (entry: HomeEntry) => string; preview: (kind: WidgetKind) => WidgetView; onAdd: (id: WidgetKindId, replace?: string) => void; onClose: () => void; t: Translate; language: string }) {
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
  return <section ref={panelRef} className="nh-add-panel nh-gallery" aria-label={t("Add a widget", "ウィジェットを足す")}>
    <header><h2>{t("Add a widget", "ウィジェットを足す")}</h2><button type="button" className="secondary" onClick={onClose}>{t("Close", "閉じる")}</button></header>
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
          return <li key={kind.id} className="nh-gallery-item">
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

type Preview = { uid: string } & Rect;

export default function NextHome({ serverURL, data: allData, actions, top, firstRun, scope, header }: NextHomeProps) {
  const base = scope ? scopedData(allData, scope.path) : allData;
  const { t, language } = useI18n();
  const [ref, board] = useBoardSize();
  const [now, setNow] = useState(() => Date.now());
  const [openMore, setOpenMore] = useState<string | null>(null);
  const [chosenProject] = useState(readChangesProject);
  const changesProject = scope ? scope.path : changesProjectFor(chosenProject, base.projects, base.sessions, base.sessionProjects);
  const [refreshKey, setRefreshKey] = useState(0);
  const [entries, saveEntries] = useHomeEntries(serverURL, !!scope);
  const [editing, setEditing] = useState(false);
  const [adding, setAdding] = useState(false);
  const [undo, setUndo] = useState<{ entry: HomeEntry; index: number } | null>(null);
  const [resetFrom, setResetFrom] = useState<HomeEntry[] | null>(null);
  const [preview, setPreview] = useState<Preview | null>(null);
  const gesture = useRef<Gesture | null>(null);
  const [announcement, setAnnouncement] = useState("");
  useEffect(() => { const timer = window.setInterval(() => setNow(Date.now()), 30_000); return () => window.clearInterval(timer); }, []);
  useEffect(() => { if (!undo) return; const timer = window.setTimeout(() => setUndo(null), UNDO_MS); return () => window.clearTimeout(timer); }, [undo]);
  useEffect(() => { if (!resetFrom) return; const timer = window.setTimeout(() => setResetFrom(null), UNDO_MS); return () => window.clearTimeout(timer); }, [resetFrom]);
  useEffect(() => { if (!editing) { setPreview(null); gesture.current = null; } }, [editing]);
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

  const sizeOf = (entry: HomeEntry): Cells => preview?.uid === entry.uid ? { w: preview.w, h: preview.h } : entryCells(entry);
  const spotOf = (entry: HomeEntry): Spot | undefined => preview?.uid === entry.uid ? { x: preview.x, y: preview.y } : entry.x !== undefined && entry.y !== undefined ? { x: entry.x, y: entry.y } : undefined;
  const boardColumns = gridColumns(board.width);
  // On a one-column board, kinds that forbid a 1-column tall shape stay one row high.
  const items: GridItem[] = entries.flatMap((entry) => {
    const kind = widgetKind(entry.kind);
    if (!kind) return [];
    const max = kind.noNarrowTall && boardColumns === 1 ? { w: kind.max.w, h: 1 } : kind.max;
    return [{ id: entry.uid, size: sizeOf(entry), min: kind.min, max, at: spotOf(entry) }];
  });
  const layout = layoutGrid(items, board.width, board.height, preview?.uid);
  /** The board with this widget at exactly `rect`, or null when it cannot sit there (others still have to fit). */
  const trialAt = (uid: string, rect: Rect): GridLayout | null => {
    const trial = items.map((item) => item.id === uid ? { ...item, size: { w: rect.w, h: rect.h }, at: { x: rect.x, y: rect.y } } : item);
    const next = layoutGrid(trial, board.width, board.height, uid);
    const placed = next.placements.find((placement) => placement.id === uid);
    const exact = !!placed && placed.column === rect.x && placed.row === rect.y && placed.columns === rect.w && placed.rows === rect.h;
    // Others may move into freed space, but never shrink or drop into "More widgets" because of this change.
    const othersKeepSize = layout.placements.every((before) => before.id === uid
      || next.placements.some((after) => after.id === before.id && after.columns === before.columns && after.rows === before.rows));
    return exact && othersKeepSize ? next : null;
  };
  const kindName = (id: WidgetKindId) => kindText(widgetKind(id)!.name, language);
  const byUid = (uid: string) => entries.find((entry) => entry.uid === uid);

  const name = (entry: HomeEntry) => {
    const own = ownProject(entry);
    const label = own ? `${kindName(entry.kind)} · ${projectName(own)}` : kindName(entry.kind);
    const same = entries.filter((other) => other.kind === entry.kind && ownProject(other) === own);
    const at = same.findIndex((other) => other.uid === entry.uid);
    return same.length > 1 && at >= 0 ? `${label} (${at + 1})` : label;
  };
  const viewOf = (entry: HomeEntry, cells: Cells) => widgetView(entry.kind, { cells, data: dataFor(ownProject(entry), feeds), actions: actionsFor(entry), t, language });
  const gridStyle = { "--nh-columns": layout.columns, "--nh-rows": layout.rows } as CSSProperties;

  const rectOf = (uid: string): Rect | undefined => {
    const placed = layout.placements.find((placement) => placement.id === uid);
    return placed && { x: placed.column, y: placed.row, w: placed.columns, h: placed.rows };
  };
  /** Saves the board as it is with this widget at `rect` (every placed widget keeps its cell). */
  const place = (entry: HomeEntry, rect: Rect, mode: Mode) => {
    const next = trialAt(entry.uid, rect);
    if (!next) {
      setAnnouncement(mode === "move"
        ? t(`No room to move ${name(entry)} there.`, `${name(entry)}をそこへ動かす場所がありません。`)
        : t(`No room to make ${name(entry)} ${rect.w} by ${rect.h}.`, `${name(entry)}を ${rect.w}×${rect.h} にする場所がありません。`));
      return;
    }
    saveEntries(pinEntries(entries, next.placements));
    setAnnouncement(mode === "move"
      ? t(`${name(entry)} is at column ${rect.x + 1}, row ${rect.y + 1}.`, `${name(entry)}を ${rect.x + 1} 列目・${rect.y + 1} 行目に動かしました。`)
      : t(`${name(entry)} is ${rect.w} by ${rect.h}.`, `${name(entry)}の大きさは ${rect.w}×${rect.h} です。`));
  };
  const stepKey = (entry: HomeEntry, kind: WidgetKind, mode: Mode) => (event: ReactKeyboardEvent<HTMLButtonElement>) => {
    const arrow = ARROWS[event.key];
    const from = rectOf(entry.uid);
    if (!arrow || !from) return;
    event.preventDefault();
    const next = transformRect(mode, from, arrow[0], arrow[1], kind, layout.columns, layout.rows);
    if (next.x === from.x && next.y === from.y && next.w === from.w && next.h === from.h) return;
    place(entry, next, mode);
  };
  /** Starts a move (card or move handle) or a corner resize; nothing changes until the pointer travels. */
  const begin = (uid: string, mode: Mode, event: ReactPointerEvent<HTMLElement>) => {
    if (!editing || event.button !== 0) return;
    const from = rectOf(uid);
    const rect = ref.current?.getBoundingClientRect();
    if (!from || !rect) return;
    if (mode !== "move") { event.preventDefault(); event.stopPropagation(); }
    gesture.current = {
      uid, mode, from, startX: event.clientX, startY: event.clientY, pointer: event.pointerId, live: mode !== "move",
      pitchX: (rect.width + GRID_GAP) / Math.max(1, layout.columns), pitchY: (rect.height + GRID_GAP) / Math.max(1, layout.rows),
    };
    try { event.currentTarget.setPointerCapture(event.pointerId); } catch {  }
  };
  const track = (event: ReactPointerEvent<HTMLElement>) => {
    const now = gesture.current;
    if (!now || now.pointer !== event.pointerId) return;
    const dxPx = event.clientX - now.startX, dyPx = event.clientY - now.startY;
    if (!now.live) {
      if (Math.hypot(dxPx, dyPx) < MOVE_SLOP) return;
      now.live = true;
    }
    const entry = byUid(now.uid);
    const kind = entry && widgetKind(entry.kind);
    if (!kind) return;
    const next = transformRect(now.mode, now.from, Math.round(dxPx / now.pitchX), Math.round(dyPx / now.pitchY), kind, layout.columns, layout.rows);
    if (preview && preview.uid === now.uid && preview.x === next.x && preview.y === next.y && preview.w === next.w && preview.h === next.h) return;
    if (trialAt(now.uid, next)) setPreview({ uid: now.uid, ...next });
  };
  const finish = (event: ReactPointerEvent<HTMLElement>) => {
    const now = gesture.current;
    if (!now || now.pointer !== event.pointerId) return;
    gesture.current = null;
    try { event.currentTarget.releasePointerCapture(event.pointerId); } catch {  }
    const entry = byUid(now.uid);
    if (now.live && preview?.uid === now.uid && entry) {
      setPreview(null);
      place(entry, preview, now.mode);
    } else setPreview(null);
  };
  const abandon = () => { if (gesture.current) { gesture.current = null; setPreview(null); } };
  const pointerHandlers = (uid: string, mode: Mode) => ({
    onPointerDown: (event: ReactPointerEvent<HTMLElement>) => begin(uid, mode, event),
    onPointerMove: track, onPointerUp: finish, onPointerCancel: abandon,
  });
  const remove = (uid: string) => {
    const result = removeEntry(entries, uid);
    saveEntries(result.entries);
    if (result.removed) setUndo(result.removed);
  };
  const duplicate = (uid: string) => {
    const source = byUid(uid);
    const next = duplicateEntry(entries, uid);
    if (!source || next.length === entries.length) return;
    saveEntries(next);
    setAnnouncement(t(`A copy of ${name(source)} was added after it.`, `${name(source)}の複製をすぐ後ろに足しました。`));
  };
  const duplicateBlocked = (entry: HomeEntry) => {
    const why = cannotAdd(entries, entry.kind);
    return why === "copies" ? { text: t(`Up to ${MAX_COPIES} of one kind`, `同じ種類は ${MAX_COPIES} つまで`), shown: true } : why === "full" ? { text: t(`Home is full (${MAX_WIDGETS})`, `Home は ${MAX_WIDGETS} 個で満杯です`), shown: false } : undefined;
  };
  const projectChoices = uniqueByFolder(allData.projects).map((project) => ({ path: project.path, name: project.name || folderName(project.path) }));
  const add = (id: WidgetKindId, replace?: string) => {
    const replaced = replace ? byUid(replace) : undefined;
    saveEntries(addEntry(entries, id, replace));
    setAdding(false);
    setAnnouncement(replaced ? t(`${kindName(id)} replaced ${name(replaced)}.`, `${name(replaced)}を${kindName(id)}に入れ替えました。`) : t(`${kindName(id)} was added.`, `${kindName(id)}を足しました。`));
  };
  const galleryPreview = (kind: WidgetKind) => widgetView(kind.id, { cells: kind.size, data: dataFor("", feeds), actions: fullActions, t, language });
  const menu = <HomeMenu t={t} items={[
    { id: "edit", label: editing ? t("Finish editing", "編集を終える") : t("Edit Home", "Home を編集"), onSelect: () => { setEditing((value) => !value); setAdding(false); } },
    { id: "add", label: t("Add widget", "ウィジェットを足す"), onSelect: () => { setEditing(true); setAdding(true); } },
    { id: "refresh", label: t("Refresh Home", "ホームを更新"), onSelect: refresh },
    { id: "reset", label: t("Reset to the default layout", "初期の配置に戻す"), onSelect: () => { setResetFrom(entries); setUndo(null); saveEntries(scope ? projectEntries() : defaultEntries()); setAnnouncement(t("Home is back to the default layout.", "Home を初期の配置に戻しました。")); } },
  ]} />;
  if (firstRun) return <div className="nh-home">{header}{top}{firstRun}</div>;
  return <div className="nh-home" data-editing={editing || undefined}>
    {!header && <h1 className="sr-only">{t("Home", "ホーム")}</h1>}
    {header}
    {top}
    {!scope && <MovedNotice key={serverURL} serverURL={serverURL} t={t} />}
    {editing && <div className="nh-edit-bar" role="toolbar" aria-label={t("Edit Home", "Home の編集")}>
      <strong>{t("Editing Home", "Home を編集中")}</strong>
      <span className="nh-note">{t("Drag a widget to move it; drag any corner to resize. Both snap to the grid.", "ウィジェットをつかんで動かし、4 つの角のどれかで大きさを変えます。どちらもマス目にそろいます。")}{entries.length >= MAX_WIDGETS && t(` Home is full (${MAX_WIDGETS}); remove one to add or duplicate.`, ` Home は ${MAX_WIDGETS} 個で満杯です。足す・複製するには 1 つ外します。`)}</span>
      <button type="button" className="secondary" onClick={() => setAdding((value) => !value)} aria-expanded={adding}>{t("Add widget", "ウィジェットを足す")}</button>
      <button type="button" onClick={() => { setEditing(false); setAdding(false); }}>{t("Done", "完了")}</button>
    </div>}
    <div className="nh-board" ref={ref} style={gridStyle} data-has-more={layout.overflow.length ? "" : undefined}>
      {!editing && menu}
      {board.width > 0 && layout.placements.map((placement) => {
        const uid = placement.id;
        const index = entries.findIndex((entry) => entry.uid === uid);
        const entry = entries[index];
        const kind = entry && widgetKind(entry.kind);
        if (!entry || !kind) return null;
        const cells = { w: placement.columns, h: placement.rows };
        const view = viewOf(entry, cells);
        const own = ownProject(entry);
        const entryName = name(entry);
        const cardHandlers = editing ? pointerHandlers(uid, "move") : {};
        return <div key={uid} className="nh-cell" data-moving={preview?.uid === uid || undefined}
          data-under-menu={!editing && placement.row === 0 && placement.column + placement.columns === layout.columns || undefined}
          style={{ gridColumn: `${placement.column + 1} / span ${placement.columns}`, gridRow: `${placement.row + 1} / span ${placement.rows}` }}
          {...cardHandlers}
          onPointerDown={editing ? (event) => {
            // Presses on controls inside the card stay with those controls.
            if ((event.target as HTMLElement).closest("button, a, input, select, textarea, [contenteditable]")) return;
            begin(uid, "move", event);
          } : undefined}>
          <WidgetFrame id={uid} name={kindName(entry.kind)} icon={kind.icon} cells={cells} {...view} detail={view.detail ?? (own ? projectName(own) : undefined)}
            edit={editing ? <EditStrip name={entryName} at={{ x: placement.column, y: placement.row }}
              onMoveKey={stepKey(entry, kind, "move")} onMoveStart={(event) => { event.stopPropagation(); begin(uid, "move", event); }}
              onRemove={() => remove(uid)}
              duplicateBlocked={duplicateBlocked(entry)} onDuplicate={() => duplicate(uid)}
              project={!scope && PROJECT_KINDS.has(entry.kind) && projectChoices.length > 1 ? { value: own, projects: projectChoices, onChange: (path) => saveEntries(setEntryProject(entries, uid, path)) } : undefined}
              t={t} /> : undefined} />
          {editing && CORNERS.map((corner) => <button key={corner} type="button" className="nh-corner" data-corner={corner} draggable={false}
            aria-label={t(`Resize ${entryName} from the ${CORNER_NAMES[corner][0]} corner, ${cells.w} by ${cells.h}`, `${entryName}の大きさを${CORNER_NAMES[corner][1]}の角で変える（${cells.w}×${cells.h}）`)}
            title={t("Drag, or use the arrow keys, to resize", "ドラッグか矢印キーで大きさを変えます")}
            {...pointerHandlers(uid, corner)} onKeyDown={stepKey(entry, kind, corner)} />)}
        </div>;
      })}
    </div>
    <span className="sr-only" role="status">{announcement}</span>
    {(layout.overflow.length > 0 || undo || resetFrom || adding) && <div className="nh-foot">
      {layout.overflow.length > 0 && <nav className="nh-more" aria-label={t("More widgets", "残りのウィジェット")}>
        <ul>{layout.overflow.map((uid) => {
          const entry = byUid(uid);
          const kind = entry && widgetKind(entry.kind);
          if (!entry || !kind) return null;
          const view = viewOf(entry, clampToKind(kind, { w: 2, h: 1 }));
          return <li key={uid}>
            <button type="button" aria-expanded={openMore === uid} aria-controls={`nh-more-${uid}`} onClick={() => setOpenMore((current) => current === uid ? null : uid)}>
              <span>{name(entry)}</span>{view.answer !== undefined && view.state !== "loading" && <strong aria-label={view.answerLabel}>{view.answer}</strong>}
            </button>
          </li>;
        })}</ul>
        {openMore && layout.overflow.includes(openMore) && (() => {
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
      </nav>}
      {resetFrom && <p className="nh-undo" role="status">{t("Home is back to the default layout.", "Home を初期の配置に戻しました。")}
        <button type="button" className="secondary" onClick={() => { saveEntries(resetFrom); setResetFrom(null); }}>{t("Undo", "元に戻す")}</button></p>}
      {undo && <p className="nh-undo" role="status">{t(`${name(undo.entry)} was removed.`, `${name(undo.entry)}を外しました。`)}
        <button type="button" className="secondary" onClick={() => { saveEntries(restoreEntry(entries, undo)); setUndo(null); }}>{t("Undo", "元に戻す")}</button></p>}
      {adding && <Gallery entries={entries} name={name} preview={galleryPreview} onAdd={add} onClose={() => setAdding(false)} t={t} language={language} />}
    </div>}
  </div>;
}
