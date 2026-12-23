import { useEffect, useMemo, useState } from "react";
import { AlertTriangle, CheckCircle2, CircleHelp, ShieldAlert, X } from "lucide-react";
import type { Approval, Notice, PendingQuestion, Run, Session, WaitingPlan } from "../../api";
import { useI18n } from "../../i18n";
import { displayDate } from "../../state";
import { waitingKindWord } from "./waiting";
import { AWAY_SHOW_MS, awayDue, collectAway } from "./awayModel";
if (typeof document !== "undefined") void import("./app.css").catch(() => {});

export default function AwaySummary({
  sessions,
  runs,
  approvals,
  questions,
  plans,
  notices,
  place,
  onOpenSession,
}: {
  sessions: Session[];
  runs: Run[];
  approvals: Approval[];
  questions?: PendingQuestion[];
  plans?: WaitingPlan[];
  notices?: Notice[];
  /** What is in front (the app tab); moving elsewhere puts the summary away. */
  place?: string;
  onOpenSession: (id: string) => void;
}) {
  const { t } = useI18n();
  const [since, setSince] = useState<number | null>(null);
  /** The pointer or the keyboard is on it: it stays while it is being read. */
  const [held, setHeld] = useState(false);

  useEffect(() => {
    let lastActive = Date.now();
    let hiddenAt = 0;
    const reveal = (from: number) => setSince((value) => value ?? from);
    const activity = () => {
      const now = Date.now();
      if (awayDue(now, lastActive)) reveal(lastActive);
      lastActive = now;
    };
    const onVisibility = () => {
      const now = Date.now();
      if (document.visibilityState === "hidden") {
        hiddenAt = now;
        lastActive = now;
      } else {
        if (hiddenAt && awayDue(now, hiddenAt)) reveal(hiddenAt);
        lastActive = now;
        hiddenAt = 0;
      }
    };
    window.addEventListener("pointerdown", activity);
    window.addEventListener("keydown", activity);
    window.addEventListener("pointermove", activity);
    document.addEventListener("visibilitychange", onVisibility);
    return () => {
      window.removeEventListener("pointerdown", activity);
      window.removeEventListener("keydown", activity);
      window.removeEventListener("pointermove", activity);
      document.removeEventListener("visibilitychange", onVisibility);
    };
  }, []);

  const titleOf = (sessionId: string) =>
    sessions.find((session) => session.id === sessionId)?.title || t("A thread", "スレッド");

  const data = useMemo(
    () => (since === null ? null : collectAway({ since, runs, approvals, questions, plans, titleOf })),

    [since, runs, approvals, questions, plans, sessions],
  );

  const total = data?.total ?? 0;
  const close = () => { setSince(null); setHeld(false); };
  useEffect(() => { setSince(null); setHeld(false); }, [place]);
  // It goes away by itself; nothing is lost, since Home and the notifications keep the same items.
  useEffect(() => {
    if (since === null || held) return;
    const timer = window.setTimeout(() => setSince(null), AWAY_SHOW_MS);
    return () => window.clearTimeout(timer);
  }, [since, held, total]);

  // Nothing happened: nothing to say. (Results still loading show up within the same time.)
  if (since === null || data === null || total === 0) return null;

  return (
    <section
      className="app-away"
      aria-labelledby="app-away-title"
      tabIndex={-1}
      onClick={close}
      onPointerEnter={() => setHeld(true)}
      onPointerLeave={() => setHeld(false)}
      onFocus={() => setHeld(true)}
      onBlur={() => setHeld(false)}
      onKeyDown={(event) => {
        if (event.key === "Escape") {
          event.preventDefault();
          close();
        }
      }}
    >
      <div className="app-away-head">
        <div>
          <h2 id="app-away-title">{t("While you were away", "離席中に起きたこと")}</h2>
          <p className="app-away-since">
            {t(`Since ${displayDate(since)}`, `${displayDate(since)} 以降`)}
          </p>
        </div>
        <button
          type="button"
          className="app-away-close"
          aria-label={t("Dismiss summary", "要約を閉じる")}
          title={t("Dismiss", "閉じる")}
          onClick={close}
        >
          <X size={15} />
        </button>
      </div>

        <div className="app-away-body">
          {data.completed.length > 0 && (
            <div className="app-away-group">
              <h3>
                <CheckCircle2 size={14} aria-hidden="true" />
                {t(`Completed (${data.completed.length})`, `完了 (${data.completed.length})`)}
              </h3>
              <ul>
                {data.completed.map((item) => (
                  <li key={item.id}>
                    <button type="button" className="app-away-item" onClick={() => onOpenSession(item.session)}>
                      <span className="app-away-title">{item.title || titleOf(item.session)}</span>
                      <span className="app-away-detail">{titleOf(item.session)}</span>
                    </button>
                  </li>
                ))}
              </ul>
            </div>
          )}
          {[
            { key: "failed", items: data.failed, mark: <AlertTriangle size={14} aria-hidden="true" />, title: t(`Failed (${data.failed.length})`, `失敗 (${data.failed.length})`) },
            { key: "unclear", items: data.unclear, mark: <CircleHelp size={14} aria-hidden="true" />, title: t(`Outcome unknown (${data.unclear.length})`, `結果が分からない (${data.unclear.length})`) },
          ].map(({ key, items, mark, title }) => items.length > 0 && (
            <div key={key} className="app-away-group">
              <h3>
                {mark}
                {title}
              </h3>
              <ul>
                {items.map((item) => (
                  <li key={item.id}>
                    <button type="button" className="app-away-item" onClick={() => onOpenSession(item.session)}>
                      <span className="app-away-title">{item.title || titleOf(item.session)}</span>
                      <span className="app-away-detail">{titleOf(item.session)}</span>
                    </button>
                  </li>
                ))}
              </ul>
            </div>
          ))}
          {data.waiting.length > 0 && (
            <div className="app-away-group">
              <h3>
                <ShieldAlert size={14} aria-hidden="true" />
                {t(`Waiting for you (${data.waiting.length})`, `判断待ち (${data.waiting.length})`)}
              </h3>
              <ul>
                {data.waiting.map((item) => (
                  <li key={item.id}>
                    <button type="button" className="app-away-item" onClick={() => onOpenSession(item.session)}>
                      <span className="app-away-title">{titleOf(item.session)}</span>
                      <span className="app-away-detail">{[waitingKindWord(item.kind, t), item.detail].filter(Boolean).join(t(": ", "："))}</span>
                    </button>
                  </li>
                ))}
              </ul>
            </div>
          )}
        </div>
    </section>
  );
}

