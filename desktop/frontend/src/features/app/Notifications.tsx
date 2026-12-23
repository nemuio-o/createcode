import { useCallback, useEffect, useRef, useSyncExternalStore } from "react";
import { useState } from "react";
import type { Approval, PendingQuestion, Run, WaitingPlan } from "../../api";
import { useI18n } from "../../i18n";
import { isCompletedStatus, isFailedStatus, isTerminalStatus, waitsSinceRun } from "./awayModel";
import { waitingEntries, waitingKindWord } from "./waiting";
import SettingsFold from "../settings/SettingsFold";
import {
  DEFAULT_NOTIFICATION_PREFS,
  readNotificationPrefs,
  writeNotificationPrefs,
} from "./notificationPrefs";
import type { NotificationPrefs } from "./notificationPrefs";
if (typeof document !== "undefined") void import("./app.css").catch(() => {});

let current = readNotificationPrefs();
const listeners = new Set<() => void>();

const emit = () => listeners.forEach((listener) => listener());
const subscribe = (listener: () => void) => {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
};
const snapshot = () => current;

export function useNotificationsPrefs(): [NotificationPrefs, (patch: Partial<NotificationPrefs>) => void] {
  const prefs = useSyncExternalStore(subscribe, snapshot, () => DEFAULT_NOTIFICATION_PREFS);
  const update = useCallback((patch: Partial<NotificationPrefs>) => {
    current = { ...current, ...patch };
    writeNotificationPrefs(current);
    emit();
  }, []);
  return [prefs, update];
}

const supported = () => typeof window !== "undefined" && "Notification" in window;
const isBackground = () =>
  typeof document !== "undefined" && (document.visibilityState === "hidden" || !document.hasFocus());

function show(title: string, body: string, tag: string, onClick?: () => void) {
  if (!supported() || Notification.permission !== "granted") return;
  try {
    const notification = new Notification(title, { body, tag });
    notification.onclick = () => {
      try {
        window.focus();
      } catch {

      }
      onClick?.();
      notification.close();
    };
  } catch {

  }
}

const firstLine = (text: string, limit = 120) => {
  const line = (text || "").trim().split(/\r?\n/)[0] || "";
  return line.length > limit ? `${line.slice(0, limit - 1)}…` : line;
};

export function useDesktopNotifications({
  runs,
  approvals,
  questions,
  plans,
  loaded = true,
  server = "",
  prefs,
  onOpen,
  titleOf,
}: {
  runs: Run[];
  approvals: Approval[];
  questions?: PendingQuestion[];
  plans?: WaitingPlan[];
  /** False until every list was read: what the first full read brings is old, not news. */
  loaded?: boolean;
  /** Another server has its own runs and decisions; a lost connection to the same one does not forget what was seen. */
  server?: string;
  prefs: NotificationPrefs;
  onOpen: (sessionId: string) => void;
  titleOf: (sessionId: string) => string;
}) {
  const { t } = useI18n();
  const seenRuns = useRef<Map<string, string> | null>(null);
  const firedRuns = useRef(new Set<string>());
  const seenWaiting = useRef<Set<string> | null>(null);
  const sources = { approvals, questions, plans };
  const live = useRef({ prefs, onOpen, titleOf, t, sources });
  live.current = { prefs, onOpen, titleOf, t, sources };

  useEffect(() => { seenRuns.current = null; seenWaiting.current = null; }, [server]);

  useEffect(() => {
    if (!loaded) return;
    const previous = seenRuns.current;
    const next = new Map<string, string>();
    for (const run of runs) next.set(run.ID, run.Status);
    seenRuns.current = next;
    if (!previous) return;
    const current = live.current;
    if (!current.prefs.enabled || !current.prefs.runFinished || !isBackground()) return;
    for (const run of runs) {
      if (!isTerminalStatus(run.Status)) continue;
      if (firedRuns.current.has(run.ID)) continue;
      const was = previous.get(run.ID);
      if (was !== undefined && isTerminalStatus(was)) continue;
      firedRuns.current.add(run.ID);
      const done = isCompletedStatus(run.Status);
      // The run that hands in a plan ends, but the thread waits for the user: that message is sent instead. An older decision hides nothing.
      if (done && current.prefs.approvalNeeded && waitingEntries(current.sources).some((item) => waitsSinceRun(run, item) || (item.session === run.SessionID && !seenWaiting.current?.has(item.id)))) continue;
      const name = current.titleOf(run.SessionID) || current.t("A thread", "スレッド");
      const [title, body] = done ? [current.t(`Done: ${name}`, `${name}: 完了`), current.t("The run finished.", "実行が完了しました。")]
        : isFailedStatus(run.Status) ? [current.t(`Failed: ${name}`, `${name}: 失敗`), current.t("The run failed.", "実行に失敗しました。")]
          : [current.t(`Outcome unknown: ${name}`, `${name}: 結果が分からない`), current.t("The run stopped before its result was saved.", "結果を保存する前に実行が止まりました。")];
      show(
        title,
        firstLine(run.Prompt) || body,
        `run-${run.ID}`,
        () => current.onOpen(run.SessionID),
      );
    }
  }, [runs, loaded]);

  useEffect(() => {
    if (!loaded) return;
    const previous = seenWaiting.current;
    const waiting = waitingEntries(sources);
    seenWaiting.current = new Set(waiting.map((item) => item.id));
    if (!previous) return;
    const current = live.current;
    if (!current.prefs.enabled || !current.prefs.approvalNeeded || !isBackground()) return;
    for (const item of waiting) {
      if (previous.has(item.id)) continue;
      const name = current.titleOf(item.session) || current.t("A thread", "スレッド");
      show(
        current.t(`Waiting for you: ${name}`, `判断待ち: ${name}`),
        item.kind === "approval" ? current.t(`The agent wants to use ${item.detail}.`, `エージェントが ${item.detail} を使おうとしています。`)
          : [waitingKindWord(item.kind, current.t), firstLine(item.detail)].filter(Boolean).join(current.t(": ", "：")),
        `waiting-${item.id}`,
        () => current.onOpen(item.session),
      );
    }
  }, [approvals, questions, plans, loaded]);
}

export function NotificationSettings() {
  const { t } = useI18n();
  const [prefs, update] = useNotificationsPrefs();
  const [permission, setPermission] = useState<NotificationPermission | "unsupported">(
    supported() ? Notification.permission : "unsupported",
  );
  const [note, setNote] = useState("");
  const granted = permission === "granted";

  async function changeEnabled(on: boolean) {
    setNote("");
    if (!on) {
      update({ enabled: false });
      return;
    }
    if (!supported()) {
      update({ enabled: false });
      setNote(t("This window cannot show system notifications.", "このウィンドウはシステム通知を表示できません。"));
      return;
    }
    let result = Notification.permission;
    if (result === "default") {
      try {
        result = await Notification.requestPermission();
      } catch {
        result = "denied";
      }
    }
    setPermission(result);
    if (result === "granted") {
      update({ enabled: true });
    } else {
      update({ enabled: false });
      setNote(
        t(
          "Notifications are blocked. Allow them for CreateCode in Windows Settings > Notifications, then turn this on again.",
          "通知がブロックされています。Windows の設定 > 通知 で CreateCode を許可してから、もう一度オンにしてください。",
        ),
      );
    }
  }

  return (
    <SettingsFold id="desktop-notifications" title={t("Desktop notifications", "デスクトップ通知")} bodyClassName="app-notify">
      <label className="check-label">
        <input
          type="checkbox"
          checked={prefs.enabled && granted}
          disabled={permission === "unsupported"}
          onChange={(event) => void changeEnabled(event.target.checked)}
        />
        {t("Show desktop notifications on this device", "この端末でデスクトップ通知を表示する")}
      </label>
      <p>
        {t(
          "Shown only while CreateCode is in the background. Click a notification to open that thread.",
          "CreateCode がバックグラウンドのときだけ表示します。通知をクリックするとそのスレッドを開きます。",
        )}
      </p>
      <div className="app-notify-options" role="group" aria-label={t("Notification events", "通知するイベント")}>
        <label className="check-label">
          <input
            type="checkbox"
            checked={prefs.runFinished}
            disabled={!prefs.enabled || !granted}
            onChange={(event) => update({ runFinished: event.target.checked })}
          />
          {t("Run finished", "実行が完了したとき")}
        </label>
        <label className="check-label">
          <input
            type="checkbox"
            checked={prefs.approvalNeeded}
            disabled={!prefs.enabled || !granted}
            onChange={(event) => update({ approvalNeeded: event.target.checked })}
          />
          {t("Waiting for your decision", "判断が必要なとき")}
        </label>
      </div>
      {note && (
        <p className="field-error" role="alert">
          {note}
        </p>
      )}
    </SettingsFold>
  );
}

