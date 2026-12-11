import { useState } from "react";
import { MessagesSquare } from "lucide-react";
import { useI18n } from "../../i18n";
import type { OpinionModelChoice } from "./opinion";
import { SecondOpinionDialog } from "./opinionDialog";

/** Opens the second-opinion dialog for one assistant reply. */
export function SecondOpinionButton({
  seq,
  request,
  reply,
  models,
  currentModel,
  onQuote,
  disabled = false,
}: {
  seq: number;
  request: string;
  reply: string;
  models: OpinionModelChoice[];
  currentModel: string;
  onQuote: (text: string) => void;
  disabled?: boolean;
}) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const label = t("Second opinion", "セカンドオピニオン");
  return (
    <>
      <button
        type="button"
        className="message-action-button"
        aria-label={label}
        aria-haspopup="dialog"
        title={t("Ask another model to review this reply", "別のモデルにこの回答をレビューさせる")}
        disabled={disabled}
        onClick={() => setOpen(true)}
      >
        <MessagesSquare size={14} aria-hidden="true" />
      </button>
      {open && (
        <SecondOpinionDialog
          seq={seq}
          request={request}
          reply={reply}
          models={models}
          currentModel={currentModel}
          onQuote={onQuote}
          onClose={() => setOpen(false)}
        />
      )}
    </>
  );
}
