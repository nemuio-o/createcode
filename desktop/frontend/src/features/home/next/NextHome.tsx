import { useEffect, useLayoutEffect, useRef, useState, type CSSProperties, type KeyboardEvent as ReactKeyboardEvent, type PointerEvent as ReactPointerEvent, type ReactNode } from "react";
import { ChevronLeft, ChevronRight, Copy, MoveDiagonal2, X } from "lucide-react";
import { useI18n } from "../../../i18n";
import { useFeeds, type Feeds } from "./feeds";
import { migrateOldLayout, oldLayoutKey } from "./migrateOldHome";
import { projectKey, uniqueByFolder, useGitSummaries, type GitSummary } from "./gitSummary";
import { useGithubSummaries, type GithubSummary } from "./githubSummary";
import { GRID_GAP, gridColumns, layoutGrid, MAX_WIDGETS, type Cells, type GridItem } from "./gridLayout";
import { addEntry, cannotAdd, defaultEntries, duplicateEntry, entryCells, homeOrderKey, MAX_COPIES, moveEntry, parseEntries, PROJECT_KINDS, projectEntries, removeEntry, resizeEntry, restoreEntry, serializeEntries, setEntryProject, type HomeEntry } from "./homeOrder";
import WidgetFrame from "./WidgetFrame";
import { HomeMenu } from "./HomeMenu";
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

function EditStrip({ name, index, count, onMove, onRemove, duplicateBlocked, onDuplicate, project, t }: { name: string; index: number; count: number; onMove: (to: number) => void; onRemove: () => void; duplicateBlocked?: { text: string; shown: boolean }; onDuplicate: () => void; project?: ProjectChoice; t: Translate }) {
  return <div className="nh-edit-strip">
    <div className="nh-edit-group">
      <button type="button" className="secondary nh-edit-icon" disabled={index === 0} aria-label={t(`Move ${name} earlier`, `${name}を前へ`)} title={t("Earlier", "前へ")} onClick={() => onMove(index - 1)}><ChevronLeft size={14} aria-hidden="true" /></button>
      <button type="button" className="secondary nh-edit-icon" disabled={index === count - 1} aria-label={t(`Move ${name} later`, `${name}を後へ`)} title={t("Later", "後へ")} onClick={() => onMove(index + 1)}><ChevronRight size={14} aria-hidden="true" /></button>
    </div>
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

type DragStart = { x: number; y: number; w: number; h: number; pitchX: number; pitchY: number; pointer: number };

/** Bottom-right handle: pointer drag snaps to whole cells; arrow keys change width / height by one cell. */
function ResizeGrabber({ name, shown, kind, columns, onPreview, onCommit, onCancel, onStep, t }: {
  name: string; shown: Cells; kind: WidgetKind; columns: number;
  onPreview: (cells: Cells) => void; onCommit: () => void; onCancel: () => void; onStep: (cells: Cells) => void; t: Translate;
}) {
  const start = useRef<DragStart | null>(null);
  const down = (event: ReactPointerEvent<HTMLButtonElement>) => {
    if (event.button !== 0) return;
    event.preventDefault();
    event.stopPropagation();
    const cell = event.currentTarget.closest<HTMLElement>(".nh-cell");
    const rect = cell?.getBoundingClientRect();
    if (!rect) return;
    start.current = { x: event.clientX, y: event.clientY, w: shown.w, h: shown.h, pitchX: (rect.width + GRID_GAP) / Math.max(1, shown.w), pitchY: (rect.height + GRID_GAP) / Math.max(1, shown.h), pointer: event.pointerId };
    try { event.currentTarget.setPointerCapture(event.pointerId); } catch {  }
    onPreview(shown);
  };
  const move = (event: ReactPointerEvent<HTMLButtonElement>) => {
    const from = start.current;
    if (!from || from.pointer !== event.pointerId) return;
    onPreview(clampToKind(kind, { w: from.w + Math.round((event.clientX - from.x) / from.pitchX), h: from.h + Math.round((event.clientY - from.y) / from.pitchY) }, columns));
  };
  const up = (event: ReactPointerEvent<HTMLButtonElement>) => {
    if (!start.current || start.current.pointer !== event.pointerId) return;
    start.current = null;
    try { event.currentTarget.releasePointerCapture(event.pointerId); } catch {  }
    onCommit();
  };
  const cancel = () => { if (start.current) { start.current = null; onCancel(); } };
  const key = (event: ReactKeyboardEvent<HTMLButtonElement>) => {
    if (event.key === "Escape" && start.current) { event.preventDefault(); cancel(); return; }
    const step = { ArrowRight: [1, 0], ArrowLeft: [-1, 0], ArrowDown: [0, 1], ArrowUp: [0, -1] }[event.key];
    if (!step) return;
    event.preventDefault();
    onStep(clampToKind(kind, { w: shown.w + step[0], h: shown.h + step[1] }, columns));
  };
  return <button type="button" className="nh-resize" draggable={false}
    aria-label={t(`Resize ${name}, ${shown.w} by ${shown.h}`, `${name}の大きさ ${shown.w}×${shown.h}`)}
    title={t("Drag, or use the arrow keys, to resize", "ドラッグか矢印キーで大きさを変えます")}
    onPointerDown={down} onPointerMove={move} onPointerUp={up} onPointerCancel={cancel} onLostPointerCapture={cancel} onKeyDown={key}>
    <MoveDiagonal2 size={14} aria-hidden="true" />
  </button>;
}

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

type Preview = { uid: string; w: number; h: number };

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
  const [dragging, setDragging] = useState<string | null>(null);
  const [resize, setResize] = useState<Preview | null>(null);
  const [announcement, setAnnouncement] = useState("");
  useEffect(() => { const timer = window.setInterval(() => setNow(Date.now()), 30_000); return () => window.clearInterval(timer); }, []);
  useEffect(() => { if (!undo) return; const timer = window.setTimeout(() => setUndo(null), UNDO_MS); return () => window.clearTimeout(timer); }, [undo]);
  useEffect(() => { if (!resetFrom) return; const timer = window.setTimeout(() => setResetFrom(null), UNDO_MS); return () => window.clearTimeout(timer); }, [resetFrom]);
  useEffect(() => { if (!editing) setResize(null); }, [editing]);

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

  const sizeOf = (entry: HomeEntry): Cells => resize?.uid === entry.uid ? { w: resize.w, h: resize.h } : entryCells(entry);
  const boardColumns = gridColumns(board.width);
  // On a one-column board, kinds that forbid a 1-column tall shape stay one row high.
  const items: GridItem[] = entries.flatMap((entry) => {
    const kind = widgetKind(entry.kind);
    if (!kind) return [];
    const max = kind.noNarrowTall && boardColumns === 1 ? { w: kind.max.w, h: 1 } : kind.max;
    return [{ id: entry.uid, size: sizeOf(entry), min: kind.min, max }];
  });
  const layout = layoutGrid(items, board.width, board.height);
  /** True when this widget would be placed at exactly these cells (not shrunk, not moved to "More widgets"). */
  const fitsAt = (uid: string, cells: Cells) => {
    const trial = items.map((item) => item.id === uid ? { ...item, size: cells } : item);
    const placed = layoutGrid(trial, board.width, board.height).placements.find((placement) => placement.id === uid);
    return !!placed && placed.columns === cells.w && placed.rows === cells.h;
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

  const move = (uid: string, to: number) => {
    const from = entries.findIndex((entry) => entry.uid === uid);
    if (from < 0) return;
    const next = moveEntry(entries, from, to);
    saveEntries(next);
    const at = next.findIndex((entry) => entry.uid === uid) + 1;
    setAnnouncement(t(`${name(entries[from])} is now ${at} of ${next.length}.`, `${name(entries[from])}は ${next.length} 個中 ${at} 番目です。`));
  };
  const resizeTo = (entry: HomeEntry, cells: Cells) => {
    const next = resizeEntry(entries, entry.uid, cells, layout.columns);
    const after = next.find((item) => item.uid === entry.uid) ?? entry;
    if (next.some((item, index) => item !== entries[index])) saveEntries(next);
    setAnnouncement(t(`${name(entry)} is ${after.w} by ${after.h}.`, `${name(entry)}の大きさは ${after.w}×${after.h} です。`));
  };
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
      <span className="nh-note">{t("Drag widgets to reorder; drag the corner handle to resize.", "ウィジェットをつかんで並べ替え、角のつまみで大きさを変えます。")}{entries.length >= MAX_WIDGETS && t(` Home is full (${MAX_WIDGETS}); remove one to add or duplicate.`, ` Home は ${MAX_WIDGETS} 個で満杯です。足す・複製するには 1 つ外します。`)}</span>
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
        return <div key={uid} className="nh-cell" data-dragging={dragging === uid || undefined} data-resizing={resize?.uid === uid || undefined}
          data-under-menu={!editing && placement.row === 0 && placement.column + placement.columns === layout.columns || undefined}
          style={{ gridColumn: `${placement.column + 1} / span ${placement.columns}`, gridRow: `${placement.row + 1} / span ${placement.rows}` }}
          draggable={editing && !resize || undefined}
          onDragStart={editing ? (event) => { if (resize) { event.preventDefault(); return; } setDragging(uid); event.dataTransfer.effectAllowed = "move"; event.dataTransfer.setData("text/plain", uid); } : undefined}
          onDragEnd={editing ? () => setDragging(null) : undefined}
          onDragOver={editing ? (event) => { if (dragging && dragging !== uid) event.preventDefault(); } : undefined}
          onDrop={editing ? (event) => { event.preventDefault(); if (dragging && dragging !== uid) move(dragging, index); setDragging(null); } : undefined}>
          <WidgetFrame id={uid} name={kindName(entry.kind)} icon={kind.icon} cells={cells} {...view} detail={view.detail ?? (own ? projectName(own) : undefined)}
            edit={editing ? <EditStrip name={entryName} index={index} count={entries.length} onMove={(to) => move(uid, to)} onRemove={() => remove(uid)}
              duplicateBlocked={duplicateBlocked(entry)} onDuplicate={() => duplicate(uid)}
              project={!scope && PROJECT_KINDS.has(entry.kind) && projectChoices.length > 1 ? { value: own, projects: projectChoices, onChange: (path) => saveEntries(setEntryProject(entries, uid, path)) } : undefined}
              t={t} /> : undefined} />
          {editing && <ResizeGrabber name={entryName} shown={cells} kind={kind} columns={layout.columns} t={t}
            onPreview={(next) => { if (fitsAt(uid, next)) setResize((current) => current?.uid === uid && current.w === next.w && current.h === next.h ? current : { uid, ...next }); }}
            onCommit={() => { const next = resize?.uid === uid ? { w: resize.w, h: resize.h } : cells; setResize(null); resizeTo(entry, next); }}
            onCancel={() => setResize(null)}
            onStep={(next) => {
              if ((next.w <= cells.w && next.h <= cells.h) || fitsAt(uid, next)) resizeTo(entry, next);
              else setAnnouncement(t(`No room to make ${entryName} ${next.w} by ${next.h}.`, `${entryName}を ${next.w}×${next.h} にする場所がありません。`));
            }} />}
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
