import { useState } from "react";
import { ScanEye } from "lucide-react";
import { useI18n } from "../../i18n";
import { ContextPanelDialog } from "./contextPanelDialog";

/** Heading button that opens the "What the AI sees" panel for this session. */
export function ContextPanelButton({ sessionID, disabled = false }: { sessionID: string; disabled?: boolean }) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  return (
    <div className="context-panel-control">
      <button
        type="button"
        className="marks-trigger"
        aria-haspopup="dialog"
        aria-expanded={open}
        title={t("What the AI sees in this session", "このセッションで AI に見えているもの")}
        disabled={disabled || !sessionID}
        onClick={() => setOpen(true)}
      >
        <ScanEye size={16} aria-hidden="true" />
        <span>{t("Context", "文脈")}</span>
      </button>
      {open && <ContextPanelDialog sessionID={sessionID} onClose={() => setOpen(false)} />}
    </div>
  );
}
