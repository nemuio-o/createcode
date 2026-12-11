import { useCallback, useEffect, useRef, useSyncExternalStore } from "react";
import { useState } from "react";
import type { Approval, Run } from "../../api";
import { useI18n } from "../../i18n";
import { isFailedStatus, isTerminalStatus } from "./awayModel";
import SettingsFold from "../settings/SettingsFold";
import {
  DEFAULT_NOTIFICATION_PREFS,
  readNotificationPrefs,
  writeNotificationPrefs,
} from "./notificationPrefs";
import type { NotificationPrefs } from "./notificationPrefs";
if (typeof document !== "undefined") void import("./app.css").catch(() => {});

/*
 * Desktop (OS) notifications are a this-device setting, default OFF. Permission
 * is requested only when the reader turns the switch on. A notification is sent
 * only while the window is hidden or unfocused, and never for an event that was
 * already announced (de-duplicated by run/approval id).
 */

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
        /* Some hosts refuse programmatic focus; the session still opens. */
      }
      onClick?.();
      notification.close();
    };
  } catch {
    /* Constructing a notification can fail on locked-down hosts. */
  }
}

const firstLine = (text: string, limit = 120) => {
  const line = (text || "").trim().split(/\r?\n/)[0] || "";
  return line.length > limit ? `${line.slice(0, limit - 1)}…` : line;
};

/**
 * Announces terminal runs and new approvals with a system notification. The
 * first data seen is the baseline, so startup never replays history.
 */
export function useDesktopNotifications({
  runs,
  approvals,
  prefs,
  onOpen,
  titleOf,
}: {
  runs: Run[];
  approvals: Approval[];
  prefs: NotificationPrefs;
  onOpen: (sessionId: string) => void;
  titleOf: (sessionId: string) => string;
}) {
  const { t } = useI18n();
  const seenRuns = useRef<Map<string, string> | null>(null);
  const firedRuns = useRef(new Set<string>());
  const seenApprovals = useRef<Set<string> | null>(null);
  const live = useRef({ prefs, onOpen, titleOf, t });
  live.current = { prefs, onOpen, titleOf, t };

  useEffect(() => {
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
      const name = current.titleOf(run.SessionID) || current.t("A session", "セッション");
      const failed = isFailedStatus(run.Status);
      show(
        failed ? current.t(`Failed: ${name}`, `${name}: 失敗`) : current.t(`Done: ${name}`, `${name}: 完了`),
        firstLine(run.Prompt) ||
          (failed ? current.t("The run failed.", "実行に失敗しました。") : current.t("The run finished.", "実行が完了しました。")),
        `run-${run.ID}`,
        () => current.onOpen(run.SessionID),
      );
    }
  }, [runs]);

  useEffect(() => {
    const previous = seenApprovals.current;
    const pending = approvals.filter((approval) => !approval.status || approval.status === "pending");
    seenApprovals.current = new Set(pending.map((approval) => approval.id));
    if (!previous) return;
    const current = live.current;
    if (!current.prefs.enabled || !current.prefs.approvalNeeded || !isBackground()) return;
    for (const approval of pending) {
      if (previous.has(approval.id)) continue;
      const name = current.titleOf(approval.session) || current.t("A session", "セッション");
      show(
        current.t(`Approval needed: ${name}`, `承認が必要です: ${name}`),
        current.t(`The agent wants to use ${approval.tool}.`, `エージェントが ${approval.tool} を使おうとしています。`),
        `approval-${approval.id}`,
        () => current.onOpen(approval.session),
      );
    }
  }, [approvals]);
}

/** Settings block: master switch plus the two events it covers. */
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
          "Shown only while CreateCode is in the background. Click a notification to open that session.",
          "CreateCode がバックグラウンドのときだけ表示します。通知をクリックするとそのセッションを開きます。",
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
          {t("Approval needed", "承認が必要なとき")}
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
