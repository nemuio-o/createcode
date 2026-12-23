import { useI18n } from "../../i18n";
import { ArrowUpRight, ChevronDown, ChevronRight, Folder, Pin, Trash2 } from "lucide-react";
import type { Approval, Notice, PendingQuestion, Project, Run, Session, WaitingPlan } from "../../api";
import { dedupeProjects, normalizePath, resolveSessionProject, sameDirectory } from "../conversation/projectLabel";
import { sessionStatus, sessionStatusLabel } from "./sessionStatus";
import SessionStatusIcon from "./SessionStatusIcon";
import { workspaceLabel } from "../app/threadTitle";

export function sessionIndicator(sessionID: string, runs: Run[], notices: Notice[]) {
  return sessionStatus(sessionID, { runs, notices, approvals: [] }).status;
}

export function groupProjectSessions(sessions: Session[], projects: Project[], associations: Record<string, string>) {
  const list = dedupeProjects(projects);
  const groups = new Map<string, { project?: Project; path: string; folders: Map<string, Session[]> }>();
  const groupAt = (path: string) => {
    const key = normalizePath(path);
    let group = groups.get(key);
    if (!group) { group = { path, folders: new Map() }; groups.set(key, group); }
    return group;
  };
  for (const project of list) groupAt(project.path).project = project;
  for (const session of sessions) {
    const group = groupAt(resolveSessionProject(session.cwd, associations[session.id] || "", list) || session.cwd);
    const folderKey = [...group.folders.keys()].find((cwd) => sameDirectory(cwd, session.cwd)) || session.cwd;
    group.folders.set(folderKey, [...(group.folders.get(folderKey) || []), session]);
  }
  return [...groups.values()].filter((group) => {
    const count = [...group.folders.values()].reduce((sum, rows) => sum + rows.length, 0);
    return count > 0 || !!group.project?.name.trim() || !!group.project?.favorite;
  });
}

export default function SidebarSessions({ sessions, projects, associations, runs, notices, approvals, questions, plans, activeSessionID, onOpenSession, onOpenProject, onPin, onTrash }: {
  sessions: Session[]; projects: Project[]; associations: Record<string, string>; runs: Run[]; notices: Notice[]; approvals: Approval[]; questions?: PendingQuestion[]; plans?: WaitingPlan[]; activeSessionID: string;
  onOpenSession: (id: string) => void; onOpenProject: (path: string) => void; onPin: (session: Session) => void; onTrash: (session: Session) => void;
}) {
  const { t } = useI18n();
  const statusFor = (session: Session) => sessionStatus(session.id, { runs, notices, approvals, questions, plans });
  function renderSections(rows: Session[], cwd: string, projectRoot = false) {
    return <div className={`session-list ${projectRoot ? "is-project-root" : ""}`}>{[...rows].sort((a, b) => Number(b.pinned) - Number(a.pinned)).map((session) => {
      const state = statusFor(session);
      const label = sessionStatusLabel(state.status, state.waiting, t);
      const title = session.title || t("Untitled thread", "無題のスレッド");
      const running = runs.some((run) => run.SessionID === session.id && ["pending", "running", "queued"].includes(run.Status));
      return <div className="session-row" key={session.id} data-thread-id={session.id}>
        <button className={`session-link ${activeSessionID === session.id ? "active" : ""}`} title={`${session.title || t("Untitled thread", "無題のスレッド")}\n${workspaceLabel(cwd, t)}\n${label}`} onClick={() => onOpenSession(session.id)}>
          <SessionStatusIcon status={state.status} waiting={state.waiting} />
          <span>{session.title || t("Untitled thread", "無題のスレッド")}</span>
        </button>
        <button className={`session-pin ${session.pinned ? "is-pinned" : ""}`} aria-label={t(`${session.pinned ? "Unpin" : "Pin"} ${session.title || t("Untitled thread", "無題のスレッド")}`, `${session.title || t("Untitled thread", "無題のスレッド")}のピンを${session.pinned ? "解除" : "固定"}`)} title={session.pinned ? t("Unpin", "ピンを外す") : t("Pin", "ピンで固定")} onClick={() => onPin(session)}><Pin size={13} aria-hidden="true" /></button>
        <button className="session-trash" aria-label={t(`Move ${title} to the trash`, `${title}をゴミ箱へ移す`)} title={running ? t("Running. Asks before stopping it and moving it to the trash.", "実行中です。止めてゴミ箱へ移すか確認します。") : t("Move to the trash", "ゴミ箱へ移す")} onClick={() => onTrash(session)}><Trash2 size={13} aria-hidden="true" /></button>
      </div>;
    })}</div>;
  }
  const groups = groupProjectSessions(sessions, projects, associations);
  return <div className="sidebar-projects">{groups.map((group) => {
    const folders = [...group.folders];
    const rootFolder = folders.find(([cwd]) => sameDirectory(cwd, group.path));
    const nestedFolders = folders.filter(([cwd]) => !sameDirectory(cwd, group.path));
    const sectionCount = [...group.folders.values()].reduce((sum, rows) => sum + rows.length, 0);
    const renderFolders = () => <>
      {rootFolder && renderSections(rootFolder[1], rootFolder[0], true)}
      {nestedFolders.map(([cwd, rows]) => <details className="sidebar-folder" key={cwd} open>
        <summary title={cwd}><span className="sidebar-disclosure-chevron" aria-hidden="true"><ChevronDown className="sidebar-chevron-open" size={12} /><ChevronRight className="sidebar-chevron-closed" size={12} /></span><Folder size={13} /><span>{workspaceLabel(cwd, t)}</span><small aria-label={t(`${rows.length} threads`, `${rows.length} スレッド`)}>{rows.length}</small></summary>
        <div className="sidebar-folder-children">{renderSections(rows, cwd)}</div>
      </details>)}
      {!group.folders.size && <p className="sidebar-empty">{t("No threads yet", "スレッドはまだありません")}</p>}
    </>;
    const projectName = group.project?.name || (group.path ? workspaceLabel(group.path, t) : t("Unassigned", "未分類"));
    // One row per project: the name toggles its threads, the arrow opens the project itself.
    return <div className={`sidebar-project-wrap ${group.project ? "has-open" : ""}`} key={group.path}>
      <details className="sidebar-project" open>
        <summary title={group.path} data-project-path={group.project?.path}><span className="sidebar-disclosure-chevron" aria-hidden="true"><ChevronDown className="sidebar-chevron-open" size={13} /><ChevronRight className="sidebar-chevron-closed" size={13} /></span><Folder size={14} /><span>{projectName}</span><small aria-label={t(`${sectionCount} threads`, `${sectionCount} スレッド`)}>{sectionCount}</small></summary>
        <div className="sidebar-project-tree is-unassigned-tree">{renderFolders()}</div>
      </details>
      {group.project && <button className="icon sidebar-project-open" data-project-path={group.path} aria-label={t(`Open project ${projectName}`, `プロジェクト「${projectName}」を開く`)} title={t("Open project", "プロジェクトを開く")} onClick={() => onOpenProject(group.path)}><ArrowUpRight size={13} /></button>}
    </div>;
  })}</div>;
}
