import { Quote } from "lucide-react";
import { useI18n } from "../../i18n";
import { selectedTextWithin } from "./quote";

/** Quotes the selected text inside this message, or the whole message when
 *  nothing is selected, back into the session composer. It reads the DOM
 *  selection at click time so the chosen portion is always what the user
 *  currently has highlighted. */
export function QuoteButton({
  text,
  onQuote,
  disabled = false,
}: {
  text: string;
  onQuote: (quoted: string) => void;
  disabled?: boolean;
}) {
  const { t } = useI18n();
  const label = t("Quote this message", "このメッセージを引用");
  return (
    <button
      type="button"
      className="message-action-button message-quote-button"
      aria-label={label}
      title={t("Quote the selection, or the whole message, into the message box", "選択範囲、またはメッセージ全体を入力欄に引用")}
      disabled={disabled}
      onMouseDown={(event) => event.preventDefault()}
      onClick={(event) => {
        const article = event.currentTarget.closest(".message");
        const selected = selectedTextWithin(article);
        onQuote(selected || text);
      }}
    >
      <Quote size={14} aria-hidden="true" />
    </button>
  );
}
