import { useI18n } from "../../../i18n";
import type { Cells } from "./gridLayout";
import type { WidgetView } from "./widgetTypes";

export type { WidgetState } from "./widgetTypes";

export type WidgetFrameProps = WidgetView & {
  id: string;
  name: string;
  cells: Cells;
  /** Edit mode: the card is a thing to move, so nothing inside it can be pressed. */
  editing?: boolean;
};

/** Numbers large, the words around them small. An answer without a number is one large word. */
function answerParts(answer: string) {
  const parts = answer.split(/(\s+)/).filter(Boolean);
  const numeric = (part: string) => /^[+−-]?\d/.test(part);
  const mixed = parts.some(numeric);
  return parts.map((text) => ({ text, small: mixed && !numeric(text), sign: text[0] === "+" ? "added" : text[0] === "−" ? "deleted" : undefined }));
}

/**
 * A card says its name small and its answer large; the body has the shape of its own information.
 * At 1x1 the name stays, so a lone number always says what it counts.
 */
export default function WidgetFrame({ id, name, cells, detail, answer, answerLabel, answerTone, answerNote, lead, signed, tint, tone, state, message, partial, action, retry, updated, children, editing }: WidgetFrameProps) {
  const { t } = useI18n();
  const headingId = `nh-${id}-title`;
  const failed = state === "failed";
  const compact = cells.w === 1 && cells.h === 1;
  const shownAnswer = failed && answer === undefined ? t("Could not read", "読めませんでした") : answer;
  const headAction = failed && retry ? { label: t("Try again", "もう一度"), onClick: retry } : action;
  // One row has no room for the very large number.
  const form = failed ? "line" : compact ? "value" : lead === "count" && (cells.h === 1 || !/^\d+(\s|$)/.test(shownAnswer ?? "")) ? "value" : lead ?? "value";
  // Beside a very large number the name already says what is counted.
  const figure = shownAnswer === undefined ? undefined : form === "count" ? shownAnswer.split(/\s/)[0] : shownAnswer;
  // A word of many letters ("Outcome unknown") is cut on a narrow card at the size of a number.
  const wordy = /^\D{7,}$/.test(figure ?? "");
  const answerColour = failed ? "error" : answerTone ?? (tone === "needs" ? "needs" : tone === "failed" ? "error" : undefined);
  // Read time: a line of its own from three rows up, else under the pointer on the name.
  const foot = !!updated && state === "ready" && cells.h >= 3;
  const shown = figure !== undefined && state !== "loading";
  return <section className="nh-widget" data-w={cells.w} data-h={cells.h} data-compact={compact || undefined} data-state={state} data-tint={state === "ready" ? tint : undefined} aria-labelledby={headingId} aria-busy={state === "loading" || undefined}>
    <header className="nh-widget-head" data-lead={form}>
      <h2 id={headingId} title={[compact ? name : "", foot ? "" : updated].filter(Boolean).join(" · ") || undefined}>{name}{detail && <small className="nh-widget-detail" title={detail}>{detail}</small>}</h2>
      {shown && <span className="nh-widget-answer" data-tone={answerColour} data-wordy={wordy || undefined} aria-label={failed ? undefined : answerLabel} title={shownAnswer}>
        {answerParts(figure).map(({ text, small, sign }, index) => small ? <small key={index}>{text}</small> : <b key={index} data-sign={signed ? sign : undefined}>{text}</b>)}
      </span>}
      {answerNote && state !== "loading" && <small className="nh-widget-answer-note">{answerNote}</small>}
      {partial && <span className="nh-widget-partial" title={partial}>{t("Partial", "一部だけ")}<span className="sr-only">: {partial}</span></span>}
      {headAction && !editing && (!compact || failed) && <button type="button" className="nh-widget-action" onClick={headAction.onClick}>{headAction.label}</button>}
    </header>
    <div className="nh-widget-body" inert={editing}>
      {state === "loading" ? <div className="nh-skeleton" aria-hidden="true"><i /><i /><i /></div>
        : state === "ready" ? children
          : <p className="nh-widget-message" role={failed ? "alert" : undefined} title={failed ? message : undefined}>{message}</p>}
    </div>
    {foot && <p className="nh-widget-updated">{updated}</p>}
  </section>;
}
