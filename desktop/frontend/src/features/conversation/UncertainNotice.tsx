import { TriangleAlert } from "lucide-react";
import { useI18n } from "../../i18n";
import type { UncertainCode } from "./uncertainOutput";

// One line under an answer the server marked as less certain (C1), with one way
// to check it. Text and an icon carry the meaning, not colour alone.
export function UncertainNotice({ reasons, onDraftPrompt, onShowTools }: {
  reasons: UncertainCode[];
  onDraftPrompt?: (text: string) => void;
  onShowTools?: () => void;
}) {
  const { t } = useI18n();
  if (!reasons.length) return null;
  return (
    <div className="message-uncertain" role="note" aria-label={t("Check this answer", "この答えを確かめる")}>
      {reasons.map((reason) => (
        <p className="message-uncertain-row" key={reason}>
          <TriangleAlert size={14} aria-hidden="true" />
          <span className="message-uncertain-text">
            <strong>{title(reason, t)}</strong>
            <span>{detail(reason, t)}</span>
          </span>
          {reason === "truncated" && onDraftPrompt ? (
            <button type="button" className="secondary" onClick={() => onDraftPrompt(t("Continue from where your last answer stopped.", "前の答えが止まった所から続けてください。"))}>
              {t("Ask to continue", "続きを頼む")}
            </button>
          ) : null}
          {reason === "tool_failed" && onShowTools ? (
            <button type="button" className="secondary" onClick={onShowTools}>
              {t("Show the failed tool", "失敗した道具を見る")}
            </button>
          ) : null}
        </p>
      ))}
    </div>
  );
}

type Translate = (english: string, japanese: string) => string;

function title(reason: UncertainCode, t: Translate) {
  if (reason === "truncated") return t("May be cut off", "途中で切れている可能性");
  if (reason === "filtered") return t("Stopped by a safety filter", "安全の仕組みで止められた");
  return t("Written after a tool failed", "道具が失敗した後の答え");
}

function detail(reason: UncertainCode, t: Translate) {
  if (reason === "truncated") return t("The model reached its length limit before finishing.", "モデルが長さの上限に達して、最後まで書けませんでした。");
  if (reason === "filtered") return t("Part of the answer may be missing. Rephrase the request or try another model.", "答えの一部が欠けているかもしれません。頼み方を変えるか、別のモデルで試してください。");
  return t("Check the tool result before relying on this answer.", "この答えを使う前に、道具の結果を確かめてください。");
}
