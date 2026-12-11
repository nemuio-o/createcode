import { useEffect, useId, useState } from "react";
import { useI18n } from "../../i18n";
import type { PendingQuestion } from "../../api";

type Choice = { picked: string[]; custom: string };

/** The labels sent for one question: the picked options plus the custom answer, if any. */
export function answerFor(choice: Choice | undefined, multi: boolean): string[] {
  const custom = choice?.custom.trim() || "";
  if (!multi) return custom ? [custom] : (choice?.picked.slice(0, 1) ?? []);
  return [...(choice?.picked ?? []), ...(custom ? [custom] : [])];
}

export type TimeLeft = { text: string; expired: boolean; soon: boolean; lastMinute: boolean; ms: number };

/** How long a question still waits. Two minutes or less is "soon" (amber, the
 *  user must act); the last minute counts in seconds. */
export function timeLeft(expiresAt: number | undefined, now: number, t: (en: string, ja: string) => string): TimeLeft | null {
  if (!expiresAt) return null;
  const ms = (expiresAt < 1e12 ? expiresAt * 1000 : expiresAt) - now;
  if (ms <= 0) return { text: t("Time is up", "期限切れ"), expired: true, soon: true, lastMinute: true, ms };
  const soon = ms <= 2 * 60_000;
  if (ms <= 60_000) {
    const seconds = Math.ceil(ms / 1000);
    return { text: t(`${seconds} s left`, `残り ${seconds} 秒`), expired: false, soon, lastMinute: true, ms };
  }
  const minutes = Math.ceil(ms / 60000);
  const text = minutes < 60 ? t(`${minutes} min left`, `残り ${minutes} 分`) : t(`${Math.floor(minutes / 60)} h ${minutes % 60} min left`, `残り ${Math.floor(minutes / 60)} 時間 ${minutes % 60} 分`);
  return { text, expired: false, soon, lastMinute: false, ms };
}

/** Why Send is still off: how many questions still need an answer. */
export function unansweredHint(total: number, answered: number, t: (en: string, ja: string) => string): string {
  const left = total - answered;
  if (left <= 0) return "";
  if (total === 1) return t("Choose an answer to send", "答えを選ぶと送れます");
  if (left === total) return total === 2 ? t("Answer both questions to send", "2 問とも答えると送れます") : t(`Answer all ${total} questions to send`, `${total} 問すべてに答えると送れます`);
  return left === 1 ? t("Answer 1 more question to send", "あと 1 問答えると送れます") : t(`Answer ${left} more questions to send`, `あと ${left} 問答えると送れます`);
}

/** One ask_user request in the decision box (C2): up to four questions, option buttons, an optional own answer, then send. */
export function QuestionCard({ question, onAnswer, onProgress, now = Date.now }: {
  question: PendingQuestion;
  onAnswer: (id: string, answers: string[][]) => Promise<void>;
  /** Called with the number of answered questions, so the box head can show progress. */
  onProgress?: (answered: number) => void;
  now?: () => number;
}) {
  const { t } = useI18n();
  const baseId = useId();
  const [choices, setChoices] = useState<Choice[]>(() => question.questions.map(() => ({ picked: [], custom: "" })));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [clock, setClock] = useState(now);
  const left = timeLeft(question.expires_at, clock, t);
  // Every 15 s is enough until the last minute; then the seconds tick each second.
  const tick = !left || left.expired ? 0 : left.ms <= 61_000 ? 1_000 : Math.min(15_000, left.ms - 60_000);
  useEffect(() => {
    if (!tick) return;
    const timer = window.setTimeout(() => setClock(now()), tick);
    return () => window.clearTimeout(timer);
  }, [tick, clock, now]);
  const update = (index: number, change: (choice: Choice) => Choice) => setChoices((all) => all.map((choice, at) => at === index ? change(choice) : choice));
  const answers = question.questions.map((item, index) => answerFor(choices[index], !!item.multi_select));
  const answered = answers.filter((answer) => answer.length > 0).length;
  const ready = answered === answers.length;
  const expired = !!left?.expired;
  useEffect(() => { onProgress?.(answered); }, [answered, onProgress]);
  const why = expired || busy ? "" : unansweredHint(answers.length, answered, t);
  const send = async () => {
    if (!ready || busy) return;
    setBusy(true);
    setError("");
    try { await onAnswer(question.id, answers); }
    catch (reason) { setError(reason instanceof Error ? reason.message : String(reason)); }
    finally { setBusy(false); }
  };
  return <form className="question-card" onSubmit={(event) => { event.preventDefault(); void send(); }}>
    {question.questions.map((item, index) => {
      const multi = !!item.multi_select;
      const choice = choices[index];
      const headingId = `${baseId}-q${index}`;
      return <fieldset key={index} className="question-item" aria-labelledby={headingId}>
        <div id={headingId} className="question-text">
          {item.header && <small>{item.header}</small>}
          <strong>{item.question}</strong>
          <span className="question-hint">{multi ? t("Choose one or more.", "1 つ以上選べます。") : t("Choose one.", "1 つ選びます。")}</span>
        </div>
        {(item.options?.length ?? 0) > 0 && <div className="question-options" role="group" aria-labelledby={headingId}>
          {item.options!.map((option) => {
            const pressed = choice.picked.includes(option.label) && (multi || !choice.custom.trim());
            return <button key={option.label} type="button" className="question-option" aria-pressed={pressed} disabled={busy || expired}
              onClick={() => update(index, (current) => multi
                ? { ...current, picked: current.picked.includes(option.label) ? current.picked.filter((label) => label !== option.label) : [...current.picked, option.label] }
                : { picked: [option.label], custom: "" })}>
              <strong>{option.label}</strong>
              {option.description && <small>{option.description}</small>}
            </button>;
          })}
        </div>}
        {item.allow_custom && <label className="question-custom">
          <span>{(item.options?.length ?? 0) > 0 ? t("Or your own answer", "ほかの答え") : t("Your answer", "答え")}</span>
          <input value={choice.custom} maxLength={500} disabled={busy || expired}
            onChange={(event) => { const value = event.target.value; update(index, (current) => ({ picked: multi ? current.picked : [], custom: value })); }} />
        </label>}
      </fieldset>;
    })}
    {error && <p className="question-error" role="alert">{error}</p>}
    <div className="question-actions">
      {left && <span className="question-left" data-expired={expired || undefined} data-soon={(left.soon && !expired) || undefined}>{left.text}</span>}
      {/* Read once, when the last minute starts; the ticking seconds stay silent. */}
      <span className="sr-only" aria-live="polite">{left?.lastMinute && !expired ? t("Less than a minute left to answer", "答えられる時間は残り 1 分を切りました") : ""}</span>
      {why && <span id={`${baseId}-why`} className="question-why">{why}</span>}
      <button type="submit" className="primary" disabled={!ready || busy || expired} aria-describedby={why ? `${baseId}-why` : undefined}>{busy ? t("Sending…", "送っています…") : t("Send answers", "答えを送る")}</button>
    </div>
  </form>;
}
