import { useEffect, useLayoutEffect, useRef, useState, type CSSProperties, type ReactNode } from "react";
import { ChevronLeft, ChevronRight, Copy, X } from "lucide-react";
import { useI18n } from "../../../i18n";
import { feedContext, type BackupRecord, type PlanItem } from "./addableWidgets";
import { feedPathsFor, useFeeds, useLocalList } from "./feeds";
import { migrateOldLayout, oldLayoutKey } from "./migrateOldHome";
import { projectKey, uniqueByFolder, useGitSummaries } from "./gitSummary";
import { useGithubSummaries, type GithubSummary } from "./githubSummary";
import { useLocalNotes } from "./localNotes";
import { layoutGrid, lightRows, MAX_WIDGETS, rowTracks, SIZE_ORDER, type GridItem, type WidgetSize } from "./gridLayout";
import { addEntry, cannotAdd, defaultEntries, duplicateEntry, entriesFor, homeOrderKey, MAX_COPIES, moveEntry, parseEntries, PROJECT_KINDS, removeEntry, resizeEntry, restoreEntry, serializeEntries, setEntryProject, setEntryView, type HomeEntry } from "./homeOrder";
import WidgetFrame from "./WidgetFrame";
import { HomeMenu } from "./HomeMenu";
import { changesProjectFor, widgetView, type NextHomeActions, type NextHomeData, type WidgetView } from "./widgets";
import { viewFor, WIDGET_KINDS, WIDGET_VIEWS, widgetKind, type WidgetKindId, type WidgetViewOption } from "./widgetKinds";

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

export type NextHomeProps = { serverURL: string; data: Omit<NextHomeData, "now" | "git" | "changesProject" | "github" | "notes" | "feeds" | "lists">; actions: NextHomeActions;
  /** Shown above the board when there is something to recover (the recovery panel renders nothing otherwise). */
  top?: ReactNode;
  /** Shown in place of the board before the first project or section exists. */
  firstRun?: ReactNode;
  /** A project tab: only this folder's work, the Changes and GitHub widgets fixed to it, its own order. */
  scope?: { path: string };
  /** Title row shown above everything (the project tab's name, path and actions). */
  header?: ReactNode;
};

/** Widgets a project tab starts with. */
const PROJECT_ORDER: readonly WidgetKindId[] = ["approvals", "running", "results", "resume", "changes", "github", "commits", "notifications"];

const CHANGES_PROJECT_KEY = "createcode.homeNext.changesProject";
const UNDO_MS = 8000;

function readChangesProject() {
  try { return window.localStorage.getItem(CHANGES_PROJECT_KEY) || ""; } catch { return ""; }
}

/** Order and preferred sizes, saved on this device per server. */
const movedKey = (serverURL: string) => `createcode.home-next.moved.v1:${serverURL.replace(/\/+$/, "")}`;

function useHomeEntries(serverURL: string, project: boolean) {
  const key = homeOrderKey(serverURL) + (project ? ":project" : "");
  const read = (): HomeEntry[] => {
    try {
      const saved = parseEntries(window.localStorage.getItem(key));
      if (saved) return saved;
      if (project) return entriesFor(PROJECT_ORDER);
      // First visit to the new Home: carry over the old layout once and remember what moved elsewhere.
      const migration = migrateOldLayout(window.localStorage.getItem(oldLayoutKey(serverURL)));
      window.localStorage.setItem(key, serializeEntries(migration.entries));
      if (migration.moved.length) window.localStorage.setItem(movedKey(serverURL), JSON.stringify(migration.moved));
      return migration.entries;
    } catch { return defaultEntries(); }
  };
  const [state, setState] = useState(() => ({ key, entries: read() }));
  if (state.key !== key) setState({ key, entries: read() });
  const save = (entries: HomeEntry[]) => {
    setState({ key, entries });
    try { window.localStorage.setItem(key, serializeEntries(entries)); } catch { /* kept until reload */ }
  };
  return [state.entries, save] as const;
}

type Translate = (english: string, japanese: string) => string;
const SIZE_NAMES: Record<WidgetSize, [string, string]> = { small: ["S", "小"], medium: ["M", "中"], large: ["L", "大"] };
const SIZE_LABELS: Record<WidgetSize, [string, string]> = { small: ["Small", "小"], medium: ["Medium", "中"], large: ["Large", "大"] };

type ProjectChoice = { value: string; projects: readonly { path: string; name: string }[]; onChange: (path: string) => void };

function EditStrip({ name, index, count, preferred, views, view, onView, onMove, onSize, onRemove, duplicateBlocked, onDuplicate, project, t, language }: { name: string; index: number; count: number; preferred: WidgetSize; views?: readonly WidgetViewOption[]; view?: string; onView: (view: string) => void; onMove: (to: number) => void; onSize: (size: WidgetSize) => void; onRemove: () => void; duplicateBlocked?: { text: string; shown: boolean }; onDuplicate: () => void; project?: ProjectChoice; t: Translate; language: string }) {
  return <div className="nh-edit-strip">
    <div className="nh-edit-group">
      <button type="button" className="secondary nh-edit-icon" disabled={index === 0} aria-label={t(`Move ${name} earlier`, `${name}を前へ`)} title={t("Earlier", "前へ")} onClick={() => onMove(index - 1)}><ChevronLeft size={14} aria-hidden="true" /></button>
      <button type="button" className="secondary nh-edit-icon" disabled={index === count - 1} aria-label={t(`Move ${name} later`, `${name}を後へ`)} title={t("Later", "後へ")} onClick={() => onMove(index + 1)}><ChevronRight size={14} aria-hidden="true" /></button>
    </div>
    {views && views.length > 1 && <div className="nh-edit-group nh-segment" role="group" aria-label={t(`How ${name} is shown`, `${name}の見せ方`)}>
      {views.map((option) => <button key={option.id} type="button" aria-pressed={view === option.id} onClick={() => onView(option.id)}>{language === "ja" ? option.name.ja : option.name.en}</button>)}
    </div>}
    <div className="nh-edit-group nh-segment" role="group" aria-label={t(`Size of ${name}`, `${name}の大きさ`)}>
      {SIZE_ORDER.map((size) => <button key={size} type="button" aria-pressed={preferred === size} aria-label={t(SIZE_LABELS[size][0], SIZE_LABELS[size][1])} onClick={() => onSize(size)}>{t(SIZE_NAMES[size][0], SIZE_NAMES[size][1])}</button>)}
    </div>
    {project && <label className="nh-edit-group nh-edit-project"><span>{t("Project", "プロジェクト")}</span>
      <select value={project.value} aria-label={t(`Project ${name} shows`, `${name}が見るプロジェクト`)} onChange={(event) => project.onChange(event.target.value)}>
        <option value="">{t("All projects", "すべて")}</option>
        {project.projects.map((item) => <option key={item.path} value={item.path}>{item.name}</option>)}
      </select></label>}
    <button type="button" className="secondary nh-edit-icon" aria-label={t(`Duplicate ${name}`, `${name}を複製`)} disabled={!!duplicateBlocked} title={duplicateBlocked?.text ?? t("Duplicate", "複製")} onClick={onDuplicate}><Copy size={14} aria-hidden="true" /></button>
    {duplicateBlocked?.shown && <span className="nh-note nh-edit-why">{duplicateBlocked.text}</span>}
    <button type="button" className="secondary nh-edit-icon nh-edit-remove" aria-label={t(`Remove ${name}`, `${name}を外す`)} title={t("Remove", "外す")} onClick={onRemove}><X size={14} aria-hidden="true" /></button>
  </div>;
}

function AddPanel({ entries, name, onAdd, onClose, t, language }: { entries: readonly HomeEntry[]; name: (entry: HomeEntry) => string; onAdd: (id: WidgetKindId, replace?: string) => void; onClose: () => void; t: Translate; language: string }) {
  const full = entries.length >= MAX_WIDGETS;
  const [replace, setReplace] = useState<string>(full ? entries.at(-1)?.uid ?? "" : "");
  const available = WIDGET_KINDS.filter((kind) => !entries.some((entry) => entry.id === kind.id));
  const panelRef = useRef<HTMLElement | null>(null);
  useEffect(() => { panelRef.current?.querySelector<HTMLElement>("button, select")?.focus(); }, []);
  useEffect(() => {
    const close = (event: KeyboardEvent) => { if (event.key === "Escape" && panelRef.current?.contains(document.activeElement)) { event.stopPropagation(); onClose(); } };
    document.addEventListener("keydown", close);
    return () => document.removeEventListener("keydown", close);
  }, [onClose]);
  return <section ref={panelRef} className="nh-add-panel" aria-label={t("Add a widget", "ウィジェットを足す")}>
    <header><h2>{t("Add a widget", "ウィジェットを足す")}</h2><button type="button" className="secondary" onClick={onClose}>{t("Close", "閉じる")}</button></header>
    {full && <label className="nh-chooser"><span>{t("Home is full (9). Replace", "Home は 9 個で満杯です。入れ替える相手")}</span>
      <select value={replace} onChange={(event) => setReplace(event.target.value)}>
        {entries.map((entry) => <option key={entry.uid} value={entry.uid}>{name(entry)}</option>)}
      </select></label>}
    {available.length ? <ul className="nh-add-list">{available.map((kind) => <li key={kind.id}>
      <button type="button" className="nh-row" onClick={() => onAdd(kind.id, full && replace ? replace : undefined)}>
        <span className="nh-row-main"><strong>{language === "ja" ? kind.question.ja : kind.question.en}</strong><small>{language === "ja" ? kind.name.ja : kind.name.en}</small></span>
      </button>
    </li>)}</ul> : <p className="nh-note">{t("Every widget is on Home.", "すべてのウィジェットが Home にあります。")}</p>}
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
    <button type="button" className="secondary" onClick={() => { try { window.localStorage.removeItem(movedKey(serverURL)); } catch { /* shown again next time */ } setMoved([]); }}>{t("OK", "分かった")}</button>
  </p>;
}

/** Narrows the Home data to one project folder. */
function scopedData(data: NextHomeProps["data"], path: string): NextHomeProps["data"] {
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

/** The frame's part of a widget view (the board reads `light` itself). */
function frameView(view: WidgetView): Omit<WidgetView, "light"> {
  const frame = { ...view };
  delete frame.light;
  return frame;
}

export default function NextHome({ serverURL, data: allData, actions, top, firstRun, scope, header }: NextHomeProps) {
  const data = scope ? scopedData(allData, scope.path) : allData;
  const { t, language } = useI18n();
  const [ref, board] = useBoardSize();
  const [now, setNow] = useState(() => Date.now());
  const [openMore, setOpenMore] = useState<string | null>(null);
  const [chosenProject, setChangesProject] = useState(readChangesProject);
  // Changes follows the user's choice; with one project, or none chosen yet, it picks one itself (the most recent).
  const changesProject = scope ? scope.path : changesProjectFor(chosenProject, data.projects, data.sessions, data.sessionProjects);
  const [gitRefresh, setGitRefresh] = useState(0);
  const [entries, saveEntries] = useHomeEntries(serverURL, !!scope);
  const [editing, setEditing] = useState(false);
  const [adding, setAdding] = useState(false);
  const [undo, setUndo] = useState<{ entry: HomeEntry; index: number } | null>(null);
  const [resetFrom, setResetFrom] = useState<HomeEntry[] | null>(null);
  const [dragging, setDragging] = useState<string | null>(null);
  const [announcement, setAnnouncement] = useState("");
  useEffect(() => { const timer = window.setInterval(() => setNow(Date.now()), 30_000); return () => window.clearInterval(timer); }, []);
  useEffect(() => { if (!undo) return; const timer = window.setTimeout(() => setUndo(null), UNDO_MS); return () => window.clearTimeout(timer); }, [undo]);
  useEffect(() => { if (!resetFrom) return; const timer = window.setTimeout(() => setResetFrom(null), UNDO_MS); return () => window.clearTimeout(timer); }, [resetFrom]);
  // A widget narrowed to one project reads that project; the others follow the Home (or the project tab).
  const entryProject = (entry: HomeEntry) => scope ? "" : entry.settings?.project || "";
  const pinned = entries.map(entryProject).filter(Boolean);
  const gitPaths = [...(changesProject ? [changesProject] : []), ...pinned, ...uniqueByFolder(data.projects).map((project) => project.path)];
  // Line counts cost more, so they are asked for only while a Changes widget shows them.
  const linesFor = entries.filter((entry) => entry.id === "changes" && entry.view === "lines").map((entry) => entryProject(entry) || changesProject).filter(Boolean);
  const git = useGitSummaries(uniqueByFolder(gitPaths.map((path) => ({ path }))).map((item) => item.path), gitRefresh, linesFor);
  const githubProject = changesProject || uniqueByFolder(data.projects)[0]?.path || "";
  const githubPaths = [githubProject, ...entries.filter((entry) => entry.id === "github").map(entryProject)].filter(Boolean);
  const githubSummaries = useGithubSummaries(githubPaths, gitRefresh);
  const githubFor = (path: string): GithubSummary => path ? githubSummaries[projectKey(path)] ?? { state: "loading" } : { state: "none" };
  const github = githubFor(githubProject);
  const notes = useLocalNotes(serverURL);
  const server = serverURL.replace(/\/+$/, "");
  const [plans, savePlans] = useLocalList<PlanItem>(`createcode.home-next.plans.v1:${server}`);
  const [backups, saveBackups] = useLocalList<BackupRecord>(`createcode.home-next.backups.v1:${server}`);
  const context = feedContext({ ...data, now, changesProject });
  const contextFor = (entry: HomeEntry) => entryProject(entry) ? feedContext({ ...scopedData(allData, entryProject(entry)), now, changesProject: entryProject(entry) }) : context;
  const feeds = useFeeds(entries.flatMap((entry) => feedPathsFor(entry.id, contextFor(entry), viewFor(entry.id, entry.view))), gitRefresh);
  const scopeProject = scope ? data.projects.find((project) => projectKey(project.path) === projectKey(scope.path)) : undefined;
  const titles = scope ? { title: scopeProject?.name || scope.path.split(/[\\/]/).filter(Boolean).at(-1) || scope.path, description: scope.path } : {};
  const fullData: NextHomeData = { ...data, ...titles, now, git, changesProject, github, notes, feeds, lists: { plans, savePlans, backups, saveBackups } };
  const projectName = (path: string) => allData.projects.find((project) => projectKey(project.path) === projectKey(path))?.name || path.split(/[\\/]/).filter(Boolean).at(-1) || path;
  const dataFor = (entry: HomeEntry): NextHomeData => {
    const project = entryProject(entry);
    return project ? { ...fullData, ...scopedData(allData, project), changesProject: project, github: githubFor(project) } : fullData;
  };
  const fullActions: NextHomeActions = {
    ...actions,
    refresh: () => { setGitRefresh((value) => value + 1); actions.refresh(); },
    chooseChangesProject: scope ? undefined : (path) => {
      setChangesProject(path);
      try { window.localStorage.setItem(CHANGES_PROJECT_KEY, path); } catch { /* the choice lasts until reload */ }
    },
  };
  const actionsFor = (entry: HomeEntry): NextHomeActions => entryProject(entry) ? { ...fullActions, chooseChangesProject: undefined } : fullActions;
  const items: GridItem[] = entries.flatMap((entry) => { const kind = widgetKind(entry.id); return kind ? [{ id: entry.uid, preferred: entry.preferred, cells: kind.cells }] : []; });
  const layout = layoutGrid(items, board.width, board.height);
  const kindName = (id: WidgetKindId) => { const kind = widgetKind(id)!; return language === "ja" ? kind.name.ja : kind.name.en; };
  const byUid = (uid: string) => entries.find((entry) => entry.uid === uid);
  // Copies that read the same thing are numbered, so each control names the copy it changes.
  const name = (entry: HomeEntry) => {
    const project = entryProject(entry);
    const base = project ? `${kindName(entry.id)} · ${projectName(project)}` : kindName(entry.id);
    const same = entries.filter((other) => other.id === entry.id && entryProject(other) === project);
    const at = same.findIndex((other) => other.uid === entry.uid);
    return same.length > 1 && at >= 0 ? `${base} (${at + 1})` : base;
  };
  const views = new Map(layout.placements.flatMap((placement) => {
    const entry = byUid(placement.id);
    return entry ? [[placement.id, widgetView(entry.id, placement.size, dataFor(entry), actionsFor(entry), t, viewFor(entry.id, entry.view))] as const] : [];
  }));
  // Rows whose widgets hold a line or less give their height to the widgets with lists.
  const light = new Set([...views].filter(([, view]) => view.light).map(([uid]) => uid));
  const gridStyle = { "--nh-columns": layout.columns, "--nh-row-tracks": rowTracks(lightRows(layout.placements, Math.max(1, layout.rows), light)) } as CSSProperties;
  const move = (uid: string, to: number) => {
    const from = entries.findIndex((entry) => entry.uid === uid);
    if (from < 0) return;
    const next = moveEntry(entries, from, to);
    saveEntries(next);
    const at = next.findIndex((entry) => entry.uid === uid) + 1;
    setAnnouncement(t(`${name(entries[from])} is now ${at} of ${next.length}.`, `${name(entries[from])}は ${next.length} 個中 ${at} 番目です。`));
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
    const why = cannotAdd(entries, entry.id);
    // A full Home is said once in the edit bar; the copy limit belongs to this widget, so it is said here.
    return why === "copies" ? { text: t(`Up to ${MAX_COPIES} of one kind`, `同じ種類は ${MAX_COPIES} つまで`), shown: true } : why === "full" ? { text: t(`Home is full (${MAX_WIDGETS})`, `Home は ${MAX_WIDGETS} 個で満杯です`), shown: false } : undefined;
  };
  const projectChoices = uniqueByFolder(allData.projects).map((project) => ({ path: project.path, name: project.name || projectName(project.path) }));
  const add = (id: WidgetKindId, replace?: string) => {
    const replaced = replace ? byUid(replace) : undefined;
    saveEntries(addEntry(entries, id, replace));
    setAdding(false);
    setAnnouncement(replaced ? t(`${kindName(id)} replaced ${name(replaced)}.`, `${name(replaced)}を${kindName(id)}に入れ替えました。`) : t(`${kindName(id)} was added.`, `${kindName(id)}を足しました。`));
  };
  const menu = <HomeMenu t={t} items={[
    { id: "edit", label: editing ? t("Finish editing", "編集を終える") : t("Edit Home", "Home を編集"), onSelect: () => { setEditing((value) => !value); setAdding(false); } },
    { id: "add", label: t("Add widget", "ウィジェットを足す"), onSelect: () => { setEditing(true); setAdding(true); } },
    { id: "refresh", label: t("Refresh Home", "ホームを更新"), onSelect: fullActions.refresh },
    { id: "reset", label: t("Reset to the default layout", "初期の配置に戻す"), onSelect: () => { setResetFrom(entries); setUndo(null); saveEntries(scope ? entriesFor(PROJECT_ORDER) : defaultEntries()); setAnnouncement(t("Home is back to the default layout.", "Home を初期の配置に戻しました。")); } },
  ]} />;
  const titleShown = layout.placements.some((placement) => placement.id === "title");
  if (firstRun) return <div className="nh-home">{header}{top}{firstRun}</div>;
  return <div className="nh-home" data-editing={editing || undefined}>
    {!header && !titleShown && <h1 className="sr-only">{t("Home", "ホーム")}</h1>}
    {header}
    {top}
    {!scope && <MovedNotice key={serverURL} serverURL={serverURL} t={t} />}
    {editing && <div className="nh-edit-bar" role="toolbar" aria-label={t("Edit Home", "Home の編集")}>
      <strong>{t("Editing Home", "Home を編集中")}</strong>
      <span className="nh-note">{t("Drag widgets, or use the arrows.", "ウィジェットをつかんで動かすか、矢印で並べます。")}{entries.length >= MAX_WIDGETS && t(` Home is full (${MAX_WIDGETS}); remove one to add or duplicate.`, ` Home は ${MAX_WIDGETS} 個で満杯です。足す・複製するには 1 つ外します。`)}</span>
      <button type="button" className="secondary" onClick={() => setAdding((value) => !value)} aria-expanded={adding}>{t("Add widget", "ウィジェットを足す")}</button>
      <button type="button" onClick={() => { setEditing(false); setAdding(false); }}>{t("Done", "完了")}</button>
    </div>}
    <div className="nh-board" ref={ref} style={gridStyle} data-has-more={layout.overflow.length ? "" : undefined}>
      {!editing && menu}
      {board.width > 0 && layout.placements.map((placement) => {
        const uid = placement.id;
        const index = entries.findIndex((entry) => entry.uid === uid);
        const entry = entries[index];
        if (!entry) return null;
        const id = entry.id;
        const view = frameView(views.get(uid) ?? widgetView(id, placement.size, dataFor(entry), actionsFor(entry), t, viewFor(id, entry.view)));
        const project = entryProject(entry);
        return <div key={uid} className="nh-cell" data-dragging={dragging === uid || undefined}
          data-under-menu={!editing && placement.row === 0 && placement.column + placement.columns === layout.columns || undefined}
          style={{ gridColumn: `${placement.column + 1} / span ${placement.columns}`, gridRow: `${placement.row + 1} / span ${placement.rows}` }}
          draggable={editing || undefined}
          onDragStart={editing ? (event) => { setDragging(uid); event.dataTransfer.effectAllowed = "move"; event.dataTransfer.setData("text/plain", uid); } : undefined}
          onDragEnd={editing ? () => setDragging(null) : undefined}
          onDragOver={editing ? (event) => { if (dragging && dragging !== uid) event.preventDefault(); } : undefined}
          onDrop={editing ? (event) => { event.preventDefault(); if (dragging && dragging !== uid) move(dragging, index); setDragging(null); } : undefined}>
          <WidgetFrame id={uid} name={kindName(id)} detail={project ? projectName(project) : undefined} size={placement.size} bare={id === "title"} {...view}
            edit={editing ? <EditStrip name={name(entry)} index={index} count={entries.length} preferred={entry.preferred} views={WIDGET_VIEWS[id]} view={viewFor(id, entry.view)} onView={(value) => saveEntries(setEntryView(entries, uid, value))} onMove={(to) => move(uid, to)} onSize={(size) => saveEntries(resizeEntry(entries, uid, size))} onRemove={() => remove(uid)}
              duplicateBlocked={duplicateBlocked(entry)} onDuplicate={() => duplicate(uid)}
              project={!scope && PROJECT_KINDS.has(id) && projectChoices.length > 1 ? { value: project, projects: projectChoices, onChange: (path) => saveEntries(setEntryProject(entries, uid, path)) } : undefined}
              t={t} language={language} /> : undefined} />
        </div>;
      })}
    </div>
    <span className="sr-only" role="status">{announcement}</span>
    {(layout.overflow.length > 0 || undo || resetFrom || adding) && <div className="nh-foot">
      {layout.overflow.length > 0 && <nav className="nh-more" aria-label={t("More widgets", "残りのウィジェット")}>
        <ul>{layout.overflow.map((uid) => {
          const entry = byUid(uid);
          if (!entry) return null;
          const view = widgetView(entry.id, "small", dataFor(entry), actionsFor(entry), t, viewFor(entry.id, entry.view));
          return <li key={uid}>
            <button type="button" aria-expanded={openMore === uid} aria-controls={`nh-more-${uid}`} onClick={() => setOpenMore((current) => current === uid ? null : uid)}>
              <span>{name(entry)}</span>{view.answer !== undefined && view.state !== "loading" && <strong aria-label={view.answerLabel}>{view.answer}</strong>}
            </button>
          </li>;
        })}</ul>
        {openMore && layout.overflow.includes(openMore) && (() => {
          const entry = byUid(openMore);
          if (!entry) return null;
          const project = entryProject(entry);
          return <div className="nh-more-panel" id={`nh-more-${openMore}`}>
            <WidgetFrame id={`more-${openMore}`} name={kindName(entry.id)} detail={project ? projectName(project) : undefined} size="medium" {...frameView(widgetView(entry.id, "medium", dataFor(entry), actionsFor(entry), t, viewFor(entry.id, entry.view)))} />
          </div>;
        })()}
      </nav>}
      {resetFrom && <p className="nh-undo" role="status">{t("Home is back to the default layout.", "Home を初期の配置に戻しました。")}
        <button type="button" className="secondary" onClick={() => { saveEntries(resetFrom); setResetFrom(null); }}>{t("Undo", "元に戻す")}</button></p>}
      {undo && <p className="nh-undo" role="status">{t(`${name(undo.entry)} was removed.`, `${name(undo.entry)}を外しました。`)}
        <button type="button" className="secondary" onClick={() => { saveEntries(restoreEntry(entries, undo)); setUndo(null); }}>{t("Undo", "元に戻す")}</button></p>}
      {adding && <AddPanel entries={entries} name={name} onAdd={add} onClose={() => setAdding(false)} t={t} language={language} />}
    </div>}
  </div>;
}
