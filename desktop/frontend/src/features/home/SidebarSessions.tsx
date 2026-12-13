import { useI18n } from "../../i18n";
import { ArrowUpRight, ChevronDown, ChevronRight, Folder, Pin } from "lucide-react";
import type { Approval, Notice, Project, Run, Session } from "../../api";
import { dedupeProjects, normalizePath, resolveSessionProject, sameDirectory } from "../conversation/projectLabel";
import { matchesShow, sessionStatus, sessionStatusLabel, type ShowFilter } from "./sessionStatus";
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

export default function SidebarSessions({ sessions, projects, associations, runs, notices, approvals, show, activeSessionID, onOpenSession, onOpenProject, onPin }: {
  sessions: Session[]; projects: Project[]; associations: Record<string, string>; runs: Run[]; notices: Notice[]; approvals: Approval[]; show: ShowFilter; activeSessionID: string;
  onOpenSession: (id: string) => void; onOpenProject: (path: string) => void; onPin: (session: Session) => void;
}) {
  const { t } = useI18n();
  const statusFor = (session: Session) => sessionStatus(session.id, { runs, notices, approvals });
  const visibleSessions = show === "all" ? sessions : sessions.filter((session) => matchesShow(statusFor(session).status, show));
  const emptyMessage = show === "approval" ? t("No threads are waiting for approval.", "承認待ちのスレッドはありません。")
    : show === "error" ? t("No threads have errors.", "エラーのあるスレッドはありません。")
      : show === "running" ? t("No threads are running.", "実行中のスレッドはありません。")
        : show === "unread" ? t("No threads have unread updates.", "未読の更新があるスレッドはありません。")
          : "";
  function renderSections(rows: Session[], cwd: string, projectRoot = false) {
    return <div className={`session-list ${projectRoot ? "is-project-root" : ""}`}>{[...rows].sort((a, b) => Number(b.pinned) - Number(a.pinned)).map((session) => {
      const state = statusFor(session);
      const label = sessionStatusLabel(state.status, state.approvalCount, t);
      return <div className="session-row" key={session.id}>
        <button className={`session-link ${activeSessionID === session.id ? "active" : ""}`} title={`${session.title || t("Untitled thread", "無題のスレッド")}\n${workspaceLabel(cwd, t)}\n${label}`} onClick={() => onOpenSession(session.id)}>
          <SessionStatusIcon status={state.status} approvalCount={state.approvalCount} />
          <span>{session.title || t("Untitled thread", "無題のスレッド")}</span>
        </button>
        <button className={`session-pin ${session.pinned ? "is-pinned" : ""}`} aria-label={t(`${session.pinned ? "Unpin" : "Pin"} ${session.title || t("Untitled thread", "無題のスレッド")}`, `${session.title || t("Untitled thread", "無題のスレッド")}のピンを${session.pinned ? "解除" : "固定"}`)} onClick={() => onPin(session)}><Pin size={12} /></button>
      </div>;
    })}</div>;
  }
  const groups = groupProjectSessions(visibleSessions, projects, associations).filter((group) => {
    if (show === "all") return true;
    return [...group.folders.values()].some((rows) => rows.length > 0);
  });
  if (show !== "all" && groups.length === 0) {
    return <div className="sidebar-projects"><p className="sidebar-empty" role="status">{emptyMessage}</p></div>;
  }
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
        <summary title={group.path}><span className="sidebar-disclosure-chevron" aria-hidden="true"><ChevronDown className="sidebar-chevron-open" size={13} /><ChevronRight className="sidebar-chevron-closed" size={13} /></span><Folder size={14} /><span>{projectName}</span><small aria-label={t(`${sectionCount} threads`, `${sectionCount} スレッド`)}>{sectionCount}</small></summary>
        <div className="sidebar-project-tree is-unassigned-tree">{renderFolders()}</div>
      </details>
      {group.project && <button className="icon sidebar-project-open" aria-label={t(`Open project ${projectName}`, `プロジェクト「${projectName}」を開く`)} title={t("Open project", "プロジェクトを開く")} onClick={() => onOpenProject(group.path)}><ArrowUpRight size={13} /></button>}
    </div>;
  })}</div>;
}
