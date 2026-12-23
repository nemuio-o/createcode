import { useCallback, useEffect, useImperativeHandle, useRef, useState } from "react";
import type { Ref } from "react";
import { CalendarClock, RefreshCw, X } from "lucide-react";
import { APIError, json } from "../../api";
import { useI18n } from "../../i18n";
import { modeLabel } from "../app/modeWords";
import { occurrenceText, repeatText } from "../app/scheduleWords";
import { PromptDialog } from "./PromptDialog";
import { runStatusLabel } from "./stateWords";

type Schedule = {
  ID: string;
  SessionID: string;
  Cwd: string;
  Prompt: string;
  Mode: string;
  Model?: string;
  AgentName?: string;
  RunAt: number;
  Status: string;
  Recurrence?: string;
  Every?: number;
  Timezone?: string;
  StopAfter?: number;
  StopAt?: number;
  Occurrence?: number;
};

function initialLocalTime() {
  const date = new Date(Date.now() + 30 * 60_000);
  date.setSeconds(0, 0);
  const local = new Date(date.getTime() - date.getTimezoneOffset() * 60_000);
  return local.toISOString().slice(0, 16);
}

function initialLocalStopTime() {
  const date = new Date(Date.now() + 30 * 86400000);
  date.setSeconds(0, 0);
  const local = new Date(date.getTime() - date.getTimezoneOffset() * 60000);
  return local.toISOString().slice(0, 16);
}

export default function SchedulePromptControl({
  sessionID,
  cwd,
  prompt,
  mode,
  model,
  agentName,
  hasAttachments = false,
  attachmentFingerprint = "",
  disabled = false,
  hideTrigger = false,
  ref,
  onActiveCountChange,
}: {
  sessionID: string;
  cwd: string;
  prompt: string;
  mode: string;
  model?: string;
  agentName?: string;
  hasAttachments?: boolean;
  attachmentFingerprint?: string;
  disabled?: boolean;
  hideTrigger?: boolean;
  ref?: Ref<{ open: () => void }>;
  onActiveCountChange?: (count: number) => void;
}) {
  const { t } = useI18n();
  const timezone = Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";
  const [open, setOpen] = useState(false);
  const [items, setItems] = useState<Schedule[]>([]);
  const [runAt, setRunAt] = useState(initialLocalTime);
  const [recurrence, setRecurrence] = useState<"" | "daily" | "weekly" | "monthly">("");
  const [every, setEvery] = useState(1);
  const [stopAfter, setStopAfter] = useState(5);
  const [stopAt, setStopAt] = useState(initialLocalStopTime);
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [attachmentsAcknowledged, setAttachmentsAcknowledged] = useState(false);
  const createKey = useRef<{ signature: string; key: string } | null>(null);
  const cancelKeys = useRef(new Map<string, string>());

  const reload = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      const result = await json<{ items?: Schedule[] }>("/schedules?status=active");
      setItems((result.items || []).filter((item) => item.SessionID === sessionID && ["pending", "running", "interrupted_unknown"].includes(item.Status)).sort((a, b) => a.RunAt - b.RunAt));
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : String(reason));
    } finally {
      setLoading(false);
    }
  }, [sessionID]);

  useEffect(() => {
    if (open) void reload();
  }, [open, reload]);

  const activeCount = items.filter((item) => item.Status === "pending" || item.Status === "running").length;
  useEffect(() => {
    onActiveCountChange?.(activeCount);
  }, [activeCount, onActiveCountChange]);

  useEffect(() => {
    if (!onActiveCountChange || !sessionID) return;
    let active = true;
    void json<{ items?: Schedule[] }>("/schedules?status=active")
      .then((result) => {
        if (!active) return;
        const next = (result.items || []).filter((item) => item.SessionID === sessionID)
          .filter((item) => item.Status === "pending" || item.Status === "running");
        onActiveCountChange(next.length);
      })
      .catch(() => {});
    return () => { active = false; };
  }, [sessionID, onActiveCountChange]);

  useEffect(() => {
    setAttachmentsAcknowledged(false);
  }, [attachmentFingerprint, hasAttachments, prompt, sessionID]);

  async function schedulePrompt() {
    const text = prompt.trim();
    const timestamp = Date.parse(runAt);
    if (!text) {
      setError(t("Write a prompt before scheduling it.", "予約する内容を入力してください。"));
      return;
    }
    if (!Number.isFinite(timestamp) || timestamp <= Date.now()) {
      setError(t("Choose a time in the future.", "未来の日時を指定してください。"));
      return;
    }
    const stopTimestamp = Date.parse(stopAt);
    if (recurrence && (!Number.isInteger(every) || every < 1 || every > 30)) {
      setError(t("Repeat interval must be between 1 and 30.", "繰り返し間隔は1〜30で指定してください。"));
      return;
    }
    if (recurrence && !(Number.isInteger(stopAfter) && (stopAfter >= 2 && stopAfter <= 10000 || stopAfter === 0 && Number.isFinite(stopTimestamp) && stopTimestamp > timestamp))) {
      setError(t("Choose a valid stop count or end date.", "有効な回数または終了日時を指定してください。"));
      return;
    }
    const body = {
      session: sessionID, cwd, prompt: text, mode, model: model || "", agentName: agentName || "", run_at: timestamp,
      recurrence, every, timezone,
      stopAfter: recurrence && stopAfter > 0 ? stopAfter : 0,
      stopAt: recurrence && stopAfter === 0 ? stopTimestamp : 0,
    };
    const signature = JSON.stringify(body);
    if (!createKey.current || createKey.current.signature !== signature) {
      createKey.current = { signature, key: crypto.randomUUID() };
    }
    setSaving(true);
    setError("");
    setNotice("");
    try {
      await json("/schedules", "POST", body, { "Idempotency-Key": createKey.current.key });
      createKey.current = null;
      setNotice(recurrence
        ? t("Recurring task scheduled. Missed occurrences will be skipped.", "繰り返しタスクを予約しました。実行できなかった回は飛ばします。")
        : t("One-time task scheduled.", "タスクを1回だけ予約しました。"));
      await reload();
    } catch (reason) {
      const refused = reason instanceof APIError && reason.status >= 400 && reason.status < 500;
      if (refused) createKey.current = null;
      await reload();
      setError(`${refused ? t("The task was not scheduled.", "タスクは予約されませんでした。") : t("Schedule result may be unknown. Refresh the list before trying again.", "予約結果が不明です。再試行前に一覧を更新してください。")} ${reason instanceof Error ? reason.message : String(reason)}`);
    } finally {
      setSaving(false);
    }
  }

  async function cancel(id: string) {
    if (saving) return;
    const key = cancelKeys.current.get(id) || crypto.randomUUID();
    cancelKeys.current.set(id, key);
    setSaving(true);
    setError("");
    setNotice("");
    try {
      await json(`/schedules/${encodeURIComponent(id)}/cancel`, "POST", undefined, { "Idempotency-Key": key });
      cancelKeys.current.delete(id);
      setNotice(t("Scheduled task cancelled.", "予約を取り消しました。"));
      await reload();
    } catch (reason) {
      if (reason instanceof APIError && reason.status >= 400 && reason.status < 500) cancelKeys.current.delete(id);
      await reload();
      setError(`${t("Cancellation result may be unknown. Refresh the list before trying again.", "取消結果が不明です。一覧を更新して状態を確認してください。")} ${reason instanceof Error ? reason.message : String(reason)}`);
    } finally {
      setSaving(false);
    }
  }

  const openDialog = () => {
    const nextRunAt = initialLocalTime();
    setRunAt(nextRunAt);
    setStopAt((current) => Date.parse(current) > Date.parse(nextRunAt) ? current : initialLocalStopTime());
    setOpen(true);
  };

  useImperativeHandle(ref, () => ({
    // The list can be read and changed at any time; only the form waits until the thread is ready.
    open() {
      if (sessionID) openDialog();
    },
  }), [sessionID]);

  const repeatParts = (item: Schedule) => item.Recurrence ? [
    repeatText(item.Recurrence, item.Every, t),
    ...(item.StopAfter ? [occurrenceText(item.Occurrence, item.StopAfter, t)]
      : item.StopAt ? [t(`until ${new Date(item.StopAt).toLocaleDateString()}`, `${new Date(item.StopAt).toLocaleDateString()}まで`)] : []),
    item.Timezone || "UTC",
  ] : [];

  // What is already scheduled comes before the form for the next one.
  const list = <section className="schedule-prompt-list" aria-label={t("Scheduled tasks", "予約の一覧")}>
      <h3>{t("Scheduled tasks", "予約の一覧")}</h3>
      {loading && <p role="status">{t("Loading…", "読み込み中…")}</p>}
      {!loading && !items.length && <p className="subtle">{t("No scheduled tasks for this conversation.", "このスレッドに予約はありません。")}</p>}
      {items.map((item) => <article key={item.ID} className={`schedule-prompt-item${item.Status === "interrupted_unknown" ? " is-interrupted" : ""}`}>
        <div><strong>{new Date(item.RunAt).toLocaleString()}</strong><span>{[item.Status === "pending" ? t("Scheduled", "予約済み") : runStatusLabel(item.Status, t), ...repeatParts(item)].join(" · ")}</span><span>{modeLabel(item.Mode, t)}{item.Model ? ` · ${item.Model}` : ""}{item.AgentName ? ` · ${item.AgentName}` : ""}</span><p>{item.Prompt}</p>
          {item.Status === "interrupted_unknown" && <p role="alert">{t("The execution lease expired before the result was saved. It may still be running, may have completed, or may have changed files. It will not run again automatically. Check this conversation and workspace before scheduling it again.", "結果を保存する前に実行リースが期限切れになりました。まだ実行中、すでに完了、またはファイルを変更した可能性があります。自動再実行はしません。再予約する前に会話と作業フォルダを確認してください。")}</p>}
          {item.Status === "running" && <p role="status">{t("This task is running and cannot be cancelled here.", "このタスクは実行中です。ここからは取り消せません。")}</p>}
        </div>
        {(item.Status === "pending" || item.Status === "interrupted_unknown") && <button type="button" className="secondary" disabled={saving} onClick={() => void cancel(item.ID)}>{item.Status === "interrupted_unknown" ? t("Dismiss", "閉じる") : item.Recurrence ? t("Cancel series", "繰り返しを停止") : t("Cancel", "取消")}</button>}
      </article>)}
    </section>;

  return <>
    {!hideTrigger && <button type="button" className="schedule-prompt-trigger" aria-label={t("Schedule this prompt", "この内容を予約")} title={t("Schedule this prompt", "この内容を予約")} disabled={disabled || !sessionID} onClick={openDialog}>
      <CalendarClock size={15} />
    </button>}
    {open && <PromptDialog className="schedule-prompt-dialog" labelledBy="schedule-prompt-title" onClose={() => setOpen(false)}>
        <header><div><CalendarClock size={17} /><h2 id="schedule-prompt-title">{t("Schedules", "予約")}</h2></div><button type="button" className="icon" aria-label={t("Close", "閉じる")} onClick={() => setOpen(false)}><X size={16} /></button></header>
        {items.length > 0 && list}
        <p className="schedule-prompt-explanation">{recurrence ? t("This repeats the current draft in this conversation until the selected stop condition. Missed occurrences are skipped.", "現在の下書きを停止条件まで繰り返し予約します。実行できなかった回は飛ばします。") : t("This schedules the current draft once in this conversation. It will not run until the selected time.", "現在の下書きをこのスレッドで1回だけ予約します。指定時刻までは実行されません。")}</p>
        {hasAttachments && <div className="schedule-prompt-attachment-warning" role="note">
          <p>{t("Scheduled tasks store the prompt as text. Attached images, PDFs, and other files are not included. Text already extracted from a PDF and shown in the draft stays in the scheduled prompt.", "予約タスクにはプロンプトを文章として保存します。添付画像・PDF・その他のファイル自体は含まれません。PDFから抽出され、下書きに表示されている文章は予約内容に残ります。")}</p>
          <label><input type="checkbox" checked={attachmentsAcknowledged} onChange={(event) => setAttachmentsAcknowledged(event.target.checked)} />{t("I understand the attachments will not be included", "添付ファイルが含まれないことを確認しました")}</label>
        </div>}
        <label>{recurrence ? t("First run at", "初回実行日時") : t("Run once at", "実行日時")}<input type="datetime-local" min={initialLocalTime()} value={runAt} onChange={(event) => { setRunAt(event.target.value); setNotice(""); }} /></label>
        {!recurrence && <small>{t(`Time is entered in your local timezone (${timezone}).`, `日時は端末の現地タイムゾーン（${timezone}）で入力されます。`)}</small>}
        <fieldset className="schedule-prompt-repeat">
          <legend>{t("Repeat", "繰り返し")}</legend>
          <label>{t("Cadence", "周期")}<select value={recurrence} onChange={(event) => setRecurrence(event.target.value as typeof recurrence)}><option value="">{t("Does not repeat", "繰り返さない")}</option><option value="daily">{t("Daily", "毎日")}</option><option value="weekly">{t("Weekly", "毎週")}</option><option value="monthly">{t("Monthly", "毎月")}</option></select></label>
          {recurrence && <>
            <label>{t("Every", "間隔")}<span className="schedule-prompt-interval"><input type="number" min={1} max={30} value={every} onChange={(event) => setEvery(Number(event.target.value))} />{recurrence === "daily" ? t("day(s)", "日ごと") : recurrence === "weekly" ? t("week(s)", "週ごと") : t("month(s)", "か月ごと")}</span></label>
            <label>{t("Stop after occurrences (2–10,000), or set to 0 to stop on a date", "指定回数で停止（2〜10,000）。日時で止める場合は0") }<input type="number" min={0} max={10000} value={stopAfter} onChange={(event) => setStopAfter(Number(event.target.value))} /></label>
            {stopAfter === 0 && <label>{t("Stop after", "終了日時")}<input type="datetime-local" min={runAt} value={stopAt} onChange={(event) => setStopAt(event.target.value)} /></label>}
            <small>{t(`Repeats at the first run's local time. Weekly uses that weekday; monthly uses that day (or the month's last day when absent). Timezone: ${timezone}. Missed times are skipped; no catch-up burst is run.`, `初回実行と同じ現地時刻に繰り返します。毎週は初回と同じ曜日、毎月は同じ日（その日がない月は月末）です。タイムゾーン: ${timezone}。実行時刻を過ぎた回は飛ばし、まとめて実行しません。`)}</small>
          </>}
        </fieldset>
        <div className="schedule-prompt-details"><span>{t("Mode", "モード")}: {modeLabel(mode, t)} · {t("Model", "モデル")}: {model || t("Workspace default", "作業フォルダの既定")}</span><span>{t("Agent", "エージェント")}: {agentName || t("None", "なし")}</span><span title={cwd}>{cwd}</span><p>{prompt.trim() || t("The current draft is empty.", "下書きが空です。")}</p></div>
        <div className="schedule-prompt-actions"><button type="button" className="secondary" disabled={saving} onClick={() => void reload()}><RefreshCw size={13} className={loading ? "spinning" : undefined} />{t("Refresh list", "一覧を更新")}</button><button type="button" className="primary" disabled={saving || disabled || !prompt.trim() || (hasAttachments && !attachmentsAcknowledged)} onClick={() => void schedulePrompt()}>{saving ? t("Saving…", "保存中…") : recurrence ? t("Schedule recurring", "繰り返し予約") : t("Schedule once", "1回予約")}</button></div>
        {(error || notice) && <p role={error ? "alert" : "status"} className={error ? "schedule-prompt-error" : "schedule-prompt-notice"}>{error || notice}</p>}
        {!items.length && list}
    </PromptDialog>}
  </>;
}
