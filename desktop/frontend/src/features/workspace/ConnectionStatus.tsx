import { useI18n } from "../../i18n";
import { createElement } from "react";
import { CircleAlert, RefreshCw } from "lucide-react";

export type APIState = "checking" | "online" | "partial" | "offline" | "auth-error";
export type EventStreamState = "connecting" | "live" | "reconnecting";
/** The colour and shape of the status mark (DESIGN 5 and 7):
 *  online = green dot, working (checking, reconnecting, catching up) = teal arrows,
 *  attention (busy, some routes failing) = amber alert, offline (no server, sign-in needed) = red alert. */
export type ConnectionTone = "online" | "working" | "attention" | "offline";

export function connectionLabel(api: APIState, stream: EventStreamState, resyncing: boolean) {
  if (api === "auth-error") return "Authentication required";
  if (api === "offline") return "Server unavailable";
  if (api === "partial") return "Some API functions unavailable";
  if (api === "checking") return "Checking server";
  if (resyncing) return "Synchronizing server state";
  if (stream === "reconnecting") return "API connected; events reconnecting";
  if (stream === "connecting") return "API connected; events connecting";
  return "Server connected";
}

export function connectionStatusLabel(
  connected: boolean,
  api: APIState,
  stream: EventStreamState,
  resyncing: boolean,
  reconnecting = false,
  busy = false,
) {
  if (busy) return "Server busy; retrying";
  if (reconnecting) return "Reconnecting to server";
  if (api === "checking") return connectionLabel(api, stream, resyncing);
  // A rejected token is its own reason, not the same grey "Not connected".
  if (!connected && api === "auth-error") return "Authentication required";
  return connected ? connectionLabel(api, stream, resyncing) : "Not connected";
}

export function connectionTone(
  connected: boolean,
  api: APIState,
  stream: EventStreamState,
  resyncing: boolean,
  reconnecting = false,
  busy = false,
): ConnectionTone {
  if (busy) return "attention";
  if (reconnecting || api === "checking") return "working";
  if (!connected || api === "offline" || api === "auth-error") return "offline";
  if (api === "partial") return "attention";
  if (resyncing || stream !== "live") return "working";
  return "online";
}

const translations: Record<string, string> = { "Authentication required": "認証が必要です", "Server unavailable": "サーバーを利用できません", "Some API functions unavailable": "一部の機能を利用できません", "Checking server": "サーバーを確認中", "Synchronizing server state": "サーバーの状態を同期中", "API connected; events reconnecting": "接続済み・更新を再接続中", "API connected; events connecting": "接続済み・更新に接続中", "Server connected": "サーバーに接続済み", "Reconnecting to server": "サーバーに再接続中", "Not connected": "未接続", "Server busy; retrying": "サーバーが混雑・再試行中" };

export default function ConnectionStatus({
  connected,
  api,
  stream,
  resyncing,
  reconnecting = false,
  busy = false,
}: {
  connected: boolean;
  api: APIState;
  stream: EventStreamState;
  resyncing: boolean;
  reconnecting?: boolean;
  busy?: boolean;
}) {
  const { language } = useI18n();
  const originalLabel = connectionStatusLabel(connected, api, stream, resyncing, reconnecting, busy);
  const label = language === "ja" ? translations[originalLabel] || originalLabel : originalLabel;
  const tone = connectionTone(connected, api, stream, resyncing, reconnecting, busy);
  // Not colour alone: anything but "online" gets a mark of its own shape as well.
  const mark = tone === "online"
    ? createElement("i", { className: "online", "aria-hidden": true })
    : createElement(tone === "working" ? RefreshCw : CircleAlert, { size: 12, "aria-hidden": true, className: "connection-status-mark" });
  return createElement(
    "div",
    {
      "aria-label": label,
      role: "status",
      title: label,
      className: "connection-status",
      "data-tone": tone,
    },
    mark,
    createElement("span", null, label),
  );
}
