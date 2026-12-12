import type { Connection } from "../../api";

type Translate = (en: string, ja: string) => string;

export type ConnectionStatusTone = "connected" | "failed" | "idle";

export function connectionStatus(connection: Connection, t: Translate): { tone: ConnectionStatusTone; text: string } {
  if (connection.connected) {
    if (connection.localPipe) return { tone: "connected", text: t("Connected to this desktop's local server", "このデスクトップのローカルサーバーに接続中") };
    const host = connectionHost(connection.baseURL);
    return { tone: "connected", text: host ? t(`Connected to ${host}`, `${host} に接続中`) : t("Connected", "接続中") };
  }
  const reason = connection.error?.trim();
  if (reason) return { tone: "failed", text: t(`Not connected: ${reason}`, `未接続: ${reason}`) };
  return { tone: "idle", text: t("Not connected", "未接続") };
}

export function connectionHost(baseURL: string): string {
  try {
    const parsed = new URL(baseURL);
    return parsed.protocol === "http:" || parsed.protocol === "https:" ? parsed.host : "";
  } catch {
    return "";
  }
}

export function connectAction(connection: Connection, url: string): "reconnect" | "connect" {
  return connection.connected && !connection.localPipe && url.trim() === connection.baseURL ? "reconnect" : "connect";
}

