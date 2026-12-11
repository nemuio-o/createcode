import { useI18n } from "../../i18n";
import { useEffect, useState } from "react";
import { json } from "../../api";

type StorageStats = {
  page_size: number;
  page_count: number;
  free_pages: number;
  db_bytes: number;
  reclaim_bytes: number;
  sessions: number;
  archived: number;
  trashed: number;
  messages: number;
  message_bytes: number;
  projects: number;
  agents: number;
};

const storageFields: Array<keyof StorageStats> = ["page_size", "page_count", "free_pages", "db_bytes", "reclaim_bytes", "sessions", "archived", "trashed", "messages", "message_bytes", "projects", "agents"];

function parseStorageStats(value: unknown): StorageStats {
  if (!value || typeof value !== "object" || storageFields.some((field) => !Number.isSafeInteger((value as Record<string, unknown>)[field]) || Number((value as Record<string, unknown>)[field]) < 0)) {
    throw new Error("The server returned invalid storage measurements.");
  }
  return value as StorageStats;
}

function formatBytes(value: number) {
  if (!Number.isFinite(value) || value < 0) return "Unavailable";
  if (value < 1024) return `${value} B`;
  const units = ["KiB", "MiB", "GiB", "TiB"];
  let size = value;
  let unit = -1;
  do {
    size /= 1024;
    unit++;
  } while (size >= 1024 && unit < units.length - 1);
  return `${size.toFixed(size >= 10 ? 0 : 1)} ${units[unit]}`;
}

function formatCount(value: number) {
  return value.toLocaleString();
}

export function StorageOverview() {
  const { t, language } = useI18n();
  const [stats, setStats] = useState<StorageStats>();
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [refresh, setRefresh] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    let current = true;
    setLoading(true);
    setError("");
    void json<unknown>("/storage", "GET", undefined, undefined, controller.signal)
      .then(parseStorageStats)
      .then((value) => { if (current) setStats(value); })
      .catch((reason: unknown) => { if (current) setError(reason instanceof Error ? reason.message : String(reason)); })
      .finally(() => { if (current) setLoading(false); });
    return () => { current = false; controller.abort(); };
  }, [refresh]);

  return (
    <section className="storage-overview" aria-label={t("Usage and storage", "使用量とストレージ")}>
      <div className="storage-overview-heading">
        <div>
          <h3>{t("Measured storage", "ストレージ測定値")}</h3>
          <p>{t("Read-only storage measurements reported by the connected server.", "接続中のサーバーから取得したストレージの測定値です。")}</p>
        </div>
        <button type="button" disabled={loading} onClick={() => setRefresh((value) => value + 1)}>{t("Refresh", "更新")}</button>
      </div>
      {loading && <p role="status">{stats ? t("Refreshing storage measurements…", "ストレージを更新中…") : t("Loading storage measurements…", "ストレージを読み込み中…")}</p>}
      {error && <div role="alert" className="session-management-load-error"><p>{t("Could not load storage measurements.", "ストレージを読み込めませんでした。")} {error}</p><button type="button" disabled={loading} onClick={() => setRefresh((value) => value + 1)}>{t("Retry loading", "再読み込み")}</button></div>}
      {error && stats && <p className="storage-overview-stale">{t("Showing the last successfully loaded measurements.", "最後に取得した測定値を表示しています。")}</p>}
      {stats && (
        <>
          <dl className="storage-overview-grid">
            <div><dt>{t("Database size", "データベース容量")}</dt><dd>{formatBytes(stats.db_bytes)}</dd></div>
            <div><dt>{t("Reclaimable database space", "回収可能な領域")}</dt><dd>{formatBytes(stats.reclaim_bytes)}</dd></div>
            <div><dt>{t("Message content", "メッセージ")}</dt><dd>{formatCount(stats.messages)} {t("messages", "件")} · {formatBytes(stats.message_bytes)}</dd></div>
            <div><dt>{t("Sessions", "セッション")}</dt><dd>{formatCount(stats.sessions)}</dd></div>
            <div><dt>{t("Archived sessions", "アーカイブ済み")}</dt><dd>{formatCount(stats.archived)}</dd></div>
            <div><dt>{t("Trashed sessions", "ゴミ箱のセッション")}</dt><dd>{formatCount(stats.trashed)}</dd></div>
            <div><dt>{t("Projects", "プロジェクト")}</dt><dd>{formatCount(stats.projects)}</dd></div>
            <div><dt>{t("Agents", "エージェント")}</dt><dd>{formatCount(stats.agents)}</dd></div>
          </dl>
          <p className="storage-overview-note">{t("Provider and model token totals, costs, budget controls, and cache usage are not available from the current API.", "現在のAPIではトークン合計、費用、予算設定、キャッシュ使用量を取得できません。")}</p>
        </>
      )}
    </section>
  );
}
