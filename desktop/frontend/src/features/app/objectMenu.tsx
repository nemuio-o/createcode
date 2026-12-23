import { Archive, Folder, FolderInput, Group, ListX, Pencil, Pin, PinOff, Plus, Square, Star, StarOff, SquareArrowOutUpRight, Trash2, X } from "lucide-react";
import type { Project, Session } from "../../api";
import type { MenuItem } from "./MenuList";

/*
 * What can be done with a thread or a project, in one order, wherever it is shown (DESIGN.md 1-1).
 * A row marks itself with data-thread-id or data-project-path; the window opens the same menu for it.
 */

type Translate = (english: string, japanese: string) => string;
export type MenuTarget = { threadID?: string; projectPath?: string; tabID?: string };

/** The thread, project or tab under a right-click or the focused control. */
export function menuTargetOf(element: Element | null): { node: HTMLElement; target: MenuTarget } | null {
  if (!element || element.closest("input, textarea, select, [contenteditable='true'], [role='menu']")) return null;
  const node = element.closest<HTMLElement>("[data-thread-id], [data-project-path], [data-tab]");
  if (!node) return null;
  const { threadId, projectPath, tab } = node.dataset;
  return { node, target: { threadID: threadId || undefined, projectPath: projectPath || undefined, tabID: tab || undefined } };
}

export type ThreadActions = {
  open: () => void;
  rename: () => void;
  pin: () => void;
  move: () => void;
  stop: () => void;
  archive: () => void;
  trash: () => void;
};

const ICON = { size: 14, "aria-hidden": true } as const;

export function threadMenuItems(session: Session, state: { showing: boolean; running: boolean; temporary: boolean }, act: ThreadActions, t: Translate): MenuItem[] {
  const busy = state.running ? t("Stop the run first.", "先に実行を止めてください。") : undefined;
  return [
    ...(state.showing ? [] : [{ id: "open", label: t("Open", "開く"), icon: <SquareArrowOutUpRight {...ICON} />, onSelect: act.open }]),
    { id: "rename", label: t("Rename thread", "名前を変更"), icon: <Pencil {...ICON} />, onSelect: act.rename },
    { id: "pin", label: session.pinned ? t("Unpin", "ピンを外す") : t("Pin", "ピンで固定"), icon: session.pinned ? <PinOff {...ICON} /> : <Pin {...ICON} />, onSelect: act.pin },
    ...(state.temporary ? [{ id: "move", label: t("Move to project…", "プロジェクトへ移す…"), icon: <FolderInput {...ICON} />, disabled: state.running, title: busy, onSelect: act.move }] : []),
    ...(state.running ? [{ id: "stop", label: t("Stop the run", "実行を止める"), icon: <Square {...ICON} />, separated: true, onSelect: act.stop }] : []),
    { id: "archive", label: t("Archive", "アーカイブ"), icon: <Archive {...ICON} />, separated: true, disabled: state.running, title: busy, onSelect: act.archive },
    // Not disabled while running: it asks before it stops the run.
    { id: "trash", label: t("Move to the trash", "ゴミ箱へ移す"), icon: <Trash2 {...ICON} />, danger: true, onSelect: act.trash },
  ];
}

export type ProjectActions = {
  open: () => void;
  newThread: () => void;
  favorite: () => void;
  rename: () => void;
  remove: () => void;
};

export function projectMenuItems(project: Project, state: { showing: boolean; offline: boolean }, act: ProjectActions, t: Translate): MenuItem[] {
  return [
    ...(state.showing ? [] : [{ id: "open", label: t("Open", "開く"), icon: <Folder {...ICON} />, onSelect: act.open }]),
    { id: "new-thread", label: t("New thread", "新しいスレッド"), icon: <Plus {...ICON} />, onSelect: act.newThread },
    { id: "favorite", label: project.favorite ? t("Remove from favorites", "お気に入りから外す") : t("Add to favorites", "お気に入りに追加"), icon: project.favorite ? <StarOff {...ICON} /> : <Star {...ICON} />, disabled: state.offline, onSelect: act.favorite },
    { id: "rename", label: t("Rename project", "名前を変更"), icon: <Pencil {...ICON} />, disabled: state.offline, onSelect: act.rename },
    { id: "remove", label: t("Remove from list", "一覧から外す"), icon: <ListX {...ICON} />, separated: true, disabled: state.offline, onSelect: act.remove },
  ];
}

export function tabMenuItems(act: { group: () => void; close?: () => void }, t: Translate): MenuItem[] {
  return [
    { id: "tab-group", label: t("Tab group…", "タブグループ…"), icon: <Group {...ICON} />, separated: true, onSelect: act.group },
    ...(act.close ? [{ id: "tab-close", label: t("Close tab", "タブを閉じる"), icon: <X {...ICON} />, onSelect: act.close }] : []),
  ];
}

/** Tab actions sit between what the object can do and what puts it away. */
export function withTabItems(items: MenuItem[], tab: MenuItem[]): MenuItem[] {
  const away = items.findIndex((item) => item.id === "archive" || item.id === "remove");
  return away < 0 ? [...items, ...tab] : [...items.slice(0, away), ...tab, ...items.slice(away)];
}
