import { useEffect, useState } from "react";
import { json, query, type QueuedInstructions as Queue } from "../../api";
import { useI18n } from "../../i18n";

/**
 * Reads the instructions the active run accepted but has not read yet. It
 * re-reads when `version` changes (a send or an inject event) and every 2s
 * while the run is active. An unreachable or older server yields null, which
 * the list reports instead of pretending the queue is empty.
 */
export function useQueuedInstructions(sessionID: string, runID: string, version: number): string[] | null | undefined {
  const [state, setState] = useState<{ key: string; pending: string[] | null }>({ key: "", pending: null });
  const key = sessionID && runID ? `${sessionID}:${runID}` : "";
  useEffect(() => {
    if (!key) return;
    let live = true;
    const load = () =>
      json<Queue>("/inject" + query({ session: sessionID, runID }))
        .then((value) => { if (live) setState({ key, pending: Array.isArray(value.pending) ? value.pending : [] }); })
        .catch(() => { if (live) setState({ key, pending: null }); });
    void load();
    const timer = setInterval(load, 2000);
    return () => { live = false; clearInterval(timer); };
  }, [key, version]);
  if (!key) return [];
  return state.key === key ? state.pending : undefined;
}

/**
 * Greyed messages under the conversation: instructions added while a run works.
 * They join the conversation before the run's next model request.
 */
export default function QueuedInstructions({ pending }: { pending: string[] | null | undefined }) {
  const { t } = useI18n();
  if (pending === undefined || (pending && pending.length === 0)) return null;
  if (pending === null) {
    return <p className="queued-instructions-note" role="status">{t("Queued instructions are not available from this server.", "待機中の指示をこのサーバーから取得できません。")}</p>;
  }
  return (
    <section className="queued-instructions" aria-label={t("Queued instructions", "待機中の指示")}>
      {pending.map((text, index) => (
        <article className="message user is-queued" key={`${index}:${text}`}>
          <div className="message-byline"><span>{t("You · queued", "あなた · 待機中")}</span></div>
          <p className="queued-instruction-text">{text}</p>
        </article>
      ))}
      <p className="queued-instructions-note">{t("Read by the run before its next model request.", "次のモデル呼び出しの前に、実行中のRunが読み込みます。")}</p>
    </section>
  );
}
