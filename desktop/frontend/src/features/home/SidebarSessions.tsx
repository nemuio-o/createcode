import { useI18n } from "../../i18n";
import { ArrowUpRight, ChevronDown, ChevronRight, Folder, Pin } from "lucide-react";
import type { Approval, Notice, Project, Run, Session } from "../../api";
import { dedupeProjects, normalizePath, resolveSessionProject, sameDirectory } from "../conversation/projectLabel";
import { matchesShow, sessionStatus, sessionStatusLabel, type ShowFilter } from "./sessionStatus";
import SessionStatusIcon from "./SessionStatusIcon";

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
  const emptyMessage = show === "approval" ? t("No sections are waiting for approval.", "承認待ちのセクションはありません。")
    : show === "error" ? t("No sections have errors.", "エラーのあるセクションはありません。")
      : show === "running" ? t("No sections are running.", "実行中のセクションはありません。")
        : show === "unread" ? t("No sections have unread updates.", "未読の更新があるセクションはありません。")
          : "";
  function renderSections(rows: Session[], cwd: string, projectRoot = false) {
    return <div className={`session-list ${projectRoot ? "is-project-root" : ""}`}>{[...rows].sort((a, b) => Number(b.pinned) - Number(a.pinned)).map((session) => {
      const state = statusFor(session);
      const label = sessionStatusLabel(state.status, state.approvalCount, t);
      return <div className="session-row" key={session.id}>
        <button className={`session-link ${activeSessionID === session.id ? "active" : ""}`} title={`${session.title || t("Untitled section", "無題のセクション")}\n${cwd}\n${label}`} onClick={() => onOpenSession(session.id)}>
          <SessionStatusIcon status={state.status} approvalCount={state.approvalCount} />
          <span>{session.title || t("Untitled section", "無題のセクション")}</span>
        </button>
        <button className={`session-pin ${session.pinned ? "is-pinned" : ""}`} aria-label={t(`${session.pinned ? "Unpin" : "Pin"} ${session.title}`, `${session.title}のピンを${session.pinned ? "解除" : "固定"}`)} onClick={() => onPin(session)}><Pin size={12} /></button>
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
        <summary title={cwd}><span className="sidebar-disclosure-chevron" aria-hidden="true"><ChevronDown className="sidebar-chevron-open" size={12} /><ChevronRight className="sidebar-chevron-closed" size={12} /></span><Folder size={13} /><span>{cwd.split(/[\\/]/).filter(Boolean).at(-1) || t("No working folder", "作業フォルダなし")}</span><small>{t(`${rows.length} sections`, `${rows.length} セクション`)}</small></summary>
        <div className="sidebar-folder-children">{renderSections(rows, cwd)}</div>
      </details>)}
      {!group.folders.size && <p className="sidebar-empty">{t("No sections in this project yet", "このプロジェクトにセクションはありません")}</p>}
    </>;
    return <details className="sidebar-project" key={group.path} open>
      <summary title={group.path}><span className="sidebar-disclosure-chevron" aria-hidden="true"><ChevronDown className="sidebar-chevron-open" size={13} /><ChevronRight className="sidebar-chevron-closed" size={13} /></span><Folder size={14} /><span>{group.project?.name || group.path.split(/[\\/]/).filter(Boolean).at(-1) || t("Unassigned", "未分類")}</span><small>{t(`${sectionCount} sections`, `${sectionCount} セクション`)}</small></summary>
      {group.project ? <div className="sidebar-project-tree"><div className="sidebar-project-workspace-row">
        <details className="sidebar-project-workspace" open>
          <summary title={t("Open project workspace", "プロジェクトの作業場所を開く") }><span className="sidebar-disclosure-chevron" aria-hidden="true"><ChevronDown className="sidebar-chevron-open" size={12} /><ChevronRight className="sidebar-chevron-closed" size={12} /></span><Folder size={13} /><span>{t("Open project", "プロジェクトを開く")}</span></summary>
          <div className="sidebar-project-workspace-children">{renderFolders()}</div>
        </details>
        <button className="icon sidebar-project-open" aria-label={t("Open project view", "プロジェクト画面を開く")} title={t("Open project view", "プロジェクト画面を開く")} onClick={() => onOpenProject(group.path)}><ArrowUpRight size={13} /></button>
      </div></div> : <div className="sidebar-project-tree is-unassigned-tree">{renderFolders()}</div>}
    </details>;
  })}</div>;
}
