/**
 * This-device desktop notification preferences. Kept as a plain module so the
 * parser is unit tested and storage access is always guarded: a private window
 * that refuses localStorage still gets the defaults.
 */
export type NotificationPrefs = {
  /** Master switch; default OFF. */
  enabled: boolean;
  /** Announce a run that finished. */
  runFinished: boolean;
  /** Announce an approval that is waiting. */
  approvalNeeded: boolean;
};

export const DEFAULT_NOTIFICATION_PREFS: NotificationPrefs = {
  enabled: false,
  runFinished: true,
  approvalNeeded: true,
};

export const NOTIFICATION_PREFS_KEY = "createcode.notifications.v1";

const pick = (value: unknown, fallback: boolean) => (typeof value === "boolean" ? value : fallback);

/** Turns arbitrary stored text into valid preferences, ignoring unknown fields. */
export function parseNotificationPrefs(raw: string | null): NotificationPrefs {
  if (!raw) return { ...DEFAULT_NOTIFICATION_PREFS };
  try {
    const value = JSON.parse(raw) as Record<string, unknown>;
    if (!value || typeof value !== "object") return { ...DEFAULT_NOTIFICATION_PREFS };
    return {
      enabled: pick(value.enabled, DEFAULT_NOTIFICATION_PREFS.enabled),
      runFinished: pick(value.runFinished, DEFAULT_NOTIFICATION_PREFS.runFinished),
      approvalNeeded: pick(value.approvalNeeded, DEFAULT_NOTIFICATION_PREFS.approvalNeeded),
    };
  } catch {
    return { ...DEFAULT_NOTIFICATION_PREFS };
  }
}

export function serializeNotificationPrefs(prefs: NotificationPrefs): string {
  return JSON.stringify({
    enabled: !!prefs.enabled,
    runFinished: !!prefs.runFinished,
    approvalNeeded: !!prefs.approvalNeeded,
  });
}

export function readNotificationPrefs(): NotificationPrefs {
  try {
    return parseNotificationPrefs(localStorage.getItem(NOTIFICATION_PREFS_KEY));
  } catch {
    return { ...DEFAULT_NOTIFICATION_PREFS };
  }
}

export function writeNotificationPrefs(prefs: NotificationPrefs): void {
  try {
    localStorage.setItem(NOTIFICATION_PREFS_KEY, serializeNotificationPrefs(prefs));
  } catch {
    /* Storage may be unavailable; the setting still applies in memory. */
  }
}
