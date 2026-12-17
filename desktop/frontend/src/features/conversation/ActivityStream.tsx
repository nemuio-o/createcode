import { memo, useMemo } from "react";
import { useI18n } from "../../i18n";
import type { EventRow, StoredMessage } from "../../api";
import { SearchHighlight } from "../search/SearchHighlight";
import { countLabel, stateWordFor, stateWordLabel } from "./stateWords";

type Activity = { title: string; detail: string; tone: string };

function describe(event: EventRow, t: (en: string, ja: string) => string): Activity {
  let data: Record<string, unknown> = {};
  try {
    const parsed: unknown = JSON.parse(event.payload);
    if (parsed && typeof parsed === "object" && !Array.isArray(parsed)) data = parsed as Record<string, unknown>;
    else if (typeof parsed === "string") data = { content: parsed };
  } catch {
    return { title: t(`Unrecognized ${event.type} event`, `不明なイベント · ${event.type}`), detail: event.payload, tone: "muted" };
  }
  const status = typeof data.status === "string" ? data.status : "";
  const word = stateWordFor(status);
  const statusText = status === "accepted" ? t(status, "受付済み") : word ? stateWordLabel(word, t) : status;
  switch (event.type) {
    case "prompt":
      return { title: status === "accepted" ? t("Run accepted","実行を受け付けました") : status === "done" ? t("Prompt request finished","指示の処理が終了しました") : t(`Prompt event${status ? ` · ${status}` : ""}`, `指示イベント${status ? ` · ${statusText}` : ""}`), detail: JSON.stringify(data, null, 2), tone: "muted" };
    case "cancel":
      return { title: t("Run cancellation requested", "実行のキャンセルを要求しました"), detail: JSON.stringify(data, null, 2), tone: "muted" };
    case "token":
      return { title: t("Assistant output event (server payload)","アシスタント出力（サーバー情報）"), detail: typeof data.content === "string" ? data.content : JSON.stringify(data, null, 2), tone: "muted" };
    case "tool":
      return { title: t(`Tool${typeof data.name === "string" ? ` · ${data.name}` : " activity"}`, `ツール${typeof data.name === "string" ? ` · ${data.name}` : "の操作"}`), detail: JSON.stringify(data, null, 2), tone: "tool" };
    case "log":
      return { title: typeof data.message === "string" ? data.message : t("Execution log","実行ログ"), detail: JSON.stringify(data, null, 2), tone: "muted" };
    case "state":
      return { title: t(`Run state${status ? ` · ${status}` : " updated"}`, `実行状態${status ? ` · ${statusText}` : "を更新"}`), detail: JSON.stringify(data, null, 2), tone: status === "failed" ? "error" : "muted" };
    case "approval":
      return { title: t(`Approval${status ? ` · ${status}` : " updated"}`, `承認${status ? ` · ${statusText}` : "を更新"}`), detail: JSON.stringify(data, null, 2), tone: "approval" };
    case "error":
      return { title: t("Execution error · retry information not provided","実行エラー · 再試行情報なし"), detail: JSON.stringify(data, null, 2), tone: "error" };
    case "notice":
      return { title: t(`Notice${status ? ` · ${status}` : ""}`, `通知${status ? ` · ${statusText}` : ""}`), detail: JSON.stringify(data, null, 2), tone: "muted" };
    case "resync":
      return { title: t("Event replay gap · saved history reloaded","イベントの欠落 · 保存済み履歴を再読込"), detail: JSON.stringify(data, null, 2), tone: "warning" };
    default:
      return { title: t(`Event · ${event.type || "unknown"}`, `イベント · ${event.type || "不明"}`), detail: JSON.stringify(data, null, 2), tone: "muted" };
  }
}

export const ActivityStream = memo(function ActivityStream({ events, messages, historyState, targetEventID, targetEventMatch, targetIntent }: {
  events: EventRow[];
  messages: StoredMessage[];
  historyState: "complete" | "incomplete" | "failed";
  targetEventID?: number;
  targetEventMatch?: { snippet: string; term: string };
  targetIntent?: { id: string; runId?: string; tool?: string; actor?: string; outcome?: string; updatedAt?: number; snippet: string; term: string };
}) {
  const { t } = useI18n();
  const { rows, hiddenCount, duplicateOutputCount } = useMemo(() => {
    const unique = events.filter((event) => {
    if (event.type !== "token") return true;
    try {
      const content = (JSON.parse(event.payload) as { content?: unknown }).content;
      return typeof content !== "string" || !messages.some((message) => message.Message.role === "assistant" && message.Message.content === content);
    } catch { return true; }
    });
    const ordered = unique.sort((a, b) => a.id - b.id);
    const rows = ordered.slice(-500);
    const target = targetEventID === undefined ? undefined : ordered.find((event) => event.id === targetEventID);
    if (target && !rows.includes(target)) rows.unshift(target);
    rows.sort((a, b) => a.id - b.id);
    return { rows, hiddenCount: Math.max(0, ordered.length - 500), duplicateOutputCount: events.length - unique.length };
  }, [events, messages, targetEventID]);
  if (!rows.length && historyState === "complete" && !targetIntent) return null;
  const recordCount = rows.length + (targetIntent ? 1 : 0);
  return (
    <section className="activity-stream" aria-label={t("Run activity", "実行アクティビティ")}>
      {/* Not shown (the merged header carries it visually), but keeps the heading order for the plan steps (h3) below. */}
      <h2 className="sr-only">{t("Run activity", "実行アクティビティ")}</h2>
      {historyState === "incomplete" && <p className="activity-gap" role="status">{t("Event history reached the 10,000-row paging limit. Some saved events may not be loaded.","イベント履歴が10,000件の上限に達したため、一部が未読込の可能性があります。")}</p>}
      {historyState === "failed" && <p className="activity-gap" role="status">{t("Saved event history could not be loaded. Reconnect to resynchronize this thread.","イベント履歴を読み込めませんでした。再接続して同期してください。")}</p>}
      {hiddenCount > 0 && <p className="activity-gap">{t(`${hiddenCount} earlier loaded events are hidden to keep this view responsive.`, `表示の応答性を保つため、以前のイベント${hiddenCount}件を省略しています。`)}</p>}
      {(targetIntent || rows.length > 0) && <details className="activity-log-details">
        <summary>
          <span>{t("Run records", "実行記録")}</span>
          <small>{countLabel(recordCount, "record", "records", t)}</small>
        </summary>
      {duplicateOutputCount > 0 && <details className="activity-gap"><summary>{t("Display details","詳細を表示")}</summary><p>{t(`${duplicateOutputCount} duplicate output ${duplicateOutputCount === 1 ? "event is" : "events are"} already shown in the conversation.`, `重複する出力${duplicateOutputCount}件は会話に表示済みです。`)}</p></details>}
      {targetIntent && <article className="activity-row tool search-target-highlight" data-intent-id={targetIntent.id} tabIndex={-1}>
        <strong>{t("Selected tool-intent record","選択したツール操作の記録")}</strong>
        <dl>
          {targetIntent.tool && <><dt>{t("Tool","ツール")}</dt><dd>{targetIntent.tool}</dd></>}
          {targetIntent.runId && <><dt>{t("Run","実行")}</dt><dd>{targetIntent.runId}</dd></>}
          {targetIntent.actor && <><dt>{t("Actor","実行者")}</dt><dd>{targetIntent.actor}</dd></>}
          {targetIntent.outcome && <><dt>{t("Outcome","結果")}</dt><dd>{targetIntent.outcome}</dd></>}
          {targetIntent.updatedAt && <><dt>{t("Recorded","記録日時")}</dt><dd>{new Date(targetIntent.updatedAt).toLocaleString()}</dd></>}
        </dl>
        <p>{t("Tool-intent metadata only. Command output is not stored in this record.","ツール操作の記録のみです。この記録にコマンド出力は保存されていません。")}</p>
        <p className="conversation-search-match"><small>{t("Search match","検索結果")}</small><br /><SearchHighlight text={targetIntent.snippet} term={targetIntent.term} /></p>
      </article>}
      {rows.map((event) => {
        const activity = describe(event, t);
        return (
          <details className={`activity-row ${activity.tone}`} data-event-id={event.id} tabIndex={-1} key={`${event.session}:${event.id}`}>
            <summary><span>{activity.title}</span><time>{event.ts > 0 ? new Date(event.ts).toLocaleTimeString() : t("Live · saved time pending","リアルタイム · 保存時刻を確認中")}</time></summary>
          {targetEventID === event.id && targetEventMatch && <p className="conversation-search-match"><small>{t("Search match","検索結果")}</small><br /><SearchHighlight text={targetEventMatch.snippet} term={targetEventMatch.term} /></p>}
            <pre>{activity.detail || t("No additional event data was provided.","追加のイベント情報はありません。")}</pre>
          </details>
        );
      })}
      </details>}
    </section>
  );
});
