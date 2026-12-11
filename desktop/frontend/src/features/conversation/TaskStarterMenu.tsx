import { useEffect, useId, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { useI18n } from "../../i18n";

export type TaskStarter = "dependency-update" | "migration-refactor";

export function appendTaskStarterPrompt(currentText: string, starter: TaskStarter, japanese: boolean) {
  const prompt = taskStarterPrompt(starter, japanese);
  return `${currentText}${currentText.trim() ? "\n\n" : ""}${prompt}`;
}

export function taskStarterPrompt(starter: TaskStarter, japanese: boolean) {
  if (starter === "dependency-update") {
    return japanese
      ? "このプロジェクトの依存関係とlockfileを調査してください。直接依存の現行版と安定最新版、互換性・破壊的変更・既知の脆弱性を確認し、安全な更新案を優先順にまとめてください。まだファイルを変更せず、install/updateコマンドも実行しないでください。変更対象ファイルと確認すべきコマンドを示し、適用前に私の承認を待ってください。\n\n対象や特に気になる依存関係: "
      : "Review this project's dependencies and lockfiles. Compare current and latest stable direct dependency versions, compatibility, breaking changes, and known vulnerabilities. Return an ordered safe update proposal. Do not edit files or run install/update commands yet. List the files and verification commands involved, then wait for my approval before applying changes.\n\nTarget or dependencies of concern: ";
  }
  return japanese
    ? "次の対象について、現在の挙動と関連モジュール/API/データ互換性を先に調査し、影響範囲を示してください。最小の段階的な移行・リファクタ案、ロールバック方法、必要な確認項目を提案してください。まだファイルを変更せず、提案への私の承認を待ってください。\n\n対象: "
    : "Analyze the target below. First map current behavior and affected modules, APIs, and data compatibility. Propose the smallest staged migration/refactor, rollback approach, and focused verification steps. Do not edit files yet; wait for my approval of the proposal.\n\nTarget: ";
}

export type TaskStarterChoice = { id: TaskStarter; label: string; hint: string };

export function taskStarterChoices(t: (english: string, japanese: string) => string): TaskStarterChoice[] {
  return [
    {
      id: "dependency-update",
      label: t("Dependency update review", "依存関係の更新案"),
      hint: t("Compare versions and risks first; no changes yet.", "版とリスクを調べます。変更はまだ行いません。"),
    },
    {
      id: "migration-refactor",
      label: t("Migration or refactor", "移行・リファクタリング"),
      hint: t("Map impact and propose a staged plan first.", "影響範囲を調べ、段階案を先に提案します。"),
    },
  ];
}

export function TaskStarterMenu({
  disabled = false,
  onSelect,
}: {
  disabled?: boolean;
  onSelect: (starter: TaskStarter) => void;
}) {
  const { t } = useI18n();
  const triggerRef = useRef<HTMLButtonElement | null>(null);
  const menuRef = useRef<HTMLDivElement | null>(null);
  const [open, setOpen] = useState(false);
  const [placement, setPlacement] = useState<{ left: number; bottom: number } | null>(null);
  const menuId = useId();
  useEffect(() => {
    if (!open) return;
    const updatePlacement = () => {
      const rect = triggerRef.current?.getBoundingClientRect();
      if (!rect) return;
      const width = Math.min(310, window.innerWidth - 16);
      setPlacement({ left: Math.max(8, Math.min(rect.left, window.innerWidth - width - 8)), bottom: Math.max(8, window.innerHeight - rect.top + 6) });
    };
    updatePlacement();
    window.addEventListener("resize", updatePlacement);
    window.addEventListener("scroll", updatePlacement, true);
    const dismiss = (event: PointerEvent) => {
      const target = event.target as Node;
      if (!triggerRef.current?.contains(target) && !menuRef.current?.contains(target)) setOpen(false);
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== "Escape") return;
      setOpen(false);
      triggerRef.current?.focus();
    };
    document.addEventListener("pointerdown", dismiss);
    document.addEventListener("keydown", onKeyDown);
    return () => {
      window.removeEventListener("resize", updatePlacement);
      window.removeEventListener("scroll", updatePlacement, true);
      document.removeEventListener("pointerdown", dismiss);
      document.removeEventListener("keydown", onKeyDown);
    };
  }, [open]);
  const choose = (starter: TaskStarter) => {
    setOpen(false);
    triggerRef.current?.focus();
    onSelect(starter);
  };

  return (
    <div className="task-starter-menu">
      <button ref={triggerRef} type="button" className="task-starter-trigger" aria-haspopup="true" aria-expanded={open} aria-controls={menuId} disabled={disabled} onClick={() => setOpen((value) => !value)}>
        {t("Task starter", "タスクのひな形")}
      </button>
      {open && placement && createPortal(
        <div id={menuId} ref={menuRef} className="task-starter-options" role="group" aria-label={t("Choose a task starter", "タスクのひな形を選択")} style={{ left: placement.left, bottom: placement.bottom }}>
          {taskStarterChoices(t).map((choice) => (
            <button key={choice.id} type="button" disabled={disabled} onClick={() => choose(choice.id)}>
              <strong>{choice.label}</strong>
              <small>{choice.hint}</small>
            </button>
          ))}
        </div>,
        document.body,
      )}
    </div>
  );
}
