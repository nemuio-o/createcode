import { useEffect, useRef, useState } from "react";
import { ChevronRight, ListTree } from "lucide-react";
import { json, query, type Run, type RunDetail } from "../../api";
import { useI18n } from "../../i18n";
import { childRunRow, formatDuration, groupChildRuns, shouldRefreshChildRuns } from "./childRuns";
import { runStatusLabel } from "./stateWords";

const message = (error: unknown) => (error instanceof Error ? error.message : String(error));

/**
 * Child runs started by one run, shown under it. The list refreshes on its own
 * while the parent or any child is still active; the child detail is the same
 * run-detail view the run history uses.
 */
export function Subagents({
  runID,
  parentStatus,
  onLoadRunDetail,
}: {
  runID: string;
  parentStatus: string;
  onLoadRunDetail?: (runID: string) => Promise<RunDetail>;
}) {
  const { t } = useI18n();
  const [children, setChildren] = useState<Run[]>([]);
  const [state, setState] = useState<"loading" | "ready" | "failed">("loading");
  const [error, setError] = useState("");
  const [openDetail, setOpenDetail] = useState("");
  const [detail, setDetail] = useState<RunDetail>();
  const [detailError, setDetailError] = useState("");
  const [detailLoading, setDetailLoading] = useState(false);
  const alive = useRef(true);

  useEffect(() => {
    alive.current = true;
    let timer: ReturnType<typeof setTimeout> | undefined;
    let cancelled = false;
    const load = async () => {
      try {
        const value = await json<{ items: Run[] | null }>(`/runs` + query({ parent: runID, limit: "50" }));
        if (cancelled || !alive.current) return;
        const items = value.items || [];
        setChildren(items);
        setState("ready");
        setError("");
        if (shouldRefreshChildRuns(parentStatus, items)) timer = setTimeout(load, 3000);
      } catch (reason) {
        if (cancelled || !alive.current) return;
        setState("failed");
        setError(message(reason));
      }
    };
    setChildren([]);
    setState("loading");
    setOpenDetail("");
    setDetail(undefined);
    void load();
    return () => {
      cancelled = true;
      alive.current = false;
      if (timer) clearTimeout(timer);
    };
  }, [runID, parentStatus]);

  const group = groupChildRuns(runID, children, 50);
  if (state === "ready" && group.children.length === 0) return null;

  async function toggleDetail(id: string) {
    if (openDetail === id) {
      setOpenDetail("");
      return;
    }
    setOpenDetail(id);
    if (!onLoadRunDetail || detail?.run.ID === id) return;
    setDetailLoading(true);
    setDetailError("");
    try {
      setDetail(await onLoadRunDetail(id));
    } catch (reason) {
      setDetailError(message(reason));
    } finally {
      setDetailLoading(false);
    }
  }

  return (
    <section className="subagents" aria-label={t("Subagents", "サブエージェント")}>
      <div className="subagents-head">
        <ListTree size={12} aria-hidden="true" />
        <span>{group.children.length === 1 ? t("1 subagent", "サブエージェント 1件") : t(`${group.children.length} subagents`, `サブエージェント ${group.children.length}件`)}</span>
      </div>
      {state === "loading" && <p className="subtle" role="status">{t("Loading subagents…", "サブエージェントを読み込み中…")}</p>}
      {state === "failed" && <p className="field-error" role="alert">{error}</p>}
      {state === "ready" && (
        <ul className="subagents-list">
          {group.children.map((child) => {
            const row = childRunRow(child);
            const duration = formatDuration(row.durationMs);
            const open = openDetail === row.id;
            return (
              <li key={row.id}>
                <div className="subagent-row">
                  <span className="subagent-name" title={row.agent || row.prompt}>{row.agent || t("Sub-agent", "サブエージェント")}</span>
                  <span className="subagent-status">{runStatusLabel(row.status, t)}</span>
                  {duration && <span className="subagent-duration">{duration}</span>}
                  {onLoadRunDetail && (
                    <button
                      type="button"
                      className="message-action-button"
                      aria-expanded={open}
                      aria-label={t(`Run detail for ${row.agent || row.id}`, `${row.agent || row.id} の実行情報`)}
                      title={t("Run detail", "実行情報")}
                      onClick={() => void toggleDetail(row.id)}
                    >
                      <ChevronRight size={13} aria-hidden="true" />
                    </button>
                  )}
                </div>
                {row.error && !open && <p className="subagent-error subagent-detail">{row.error}</p>}
                {open && (
                  <div className="subagent-detail">
                    {detailLoading ? (
                      <span role="status">{t("Loading run detail…", "実行情報を読み込み中…")}</span>
                    ) : detailError ? (
                      <span className="subagent-error" role="alert">{detailError}</span>
                    ) : detail && detail.run.ID === row.id ? (
                      <>
                        <dl>
                          <div><dt>{t("Duration", "所要時間")}</dt><dd>{formatDuration(detail.duration_ms) || "0 ms"}</dd></div>
                          <div><dt>{t("Tool operations", "ツール操作")}</dt><dd>{detail.intents?.length ?? 0}</dd></div>
                          <div><dt>{t("Pending", "保留")}</dt><dd>{detail.pending}</dd></div>
                        </dl>
                        {detail.run.Prompt?.trim() && <pre>{detail.run.Prompt}</pre>}
                        {row.error && <span className="subagent-error">{row.error}</span>}
                      </>
                    ) : (
                      <span>{row.id}</span>
                    )}
                  </div>
                )}
              </li>
            );
          })}
        </ul>
      )}
      {group.truncated && <p className="subtle">{t("Showing the 50 most recent subagents.", "新しいサブエージェントを50件表示しています。")}</p>}
    </section>
  );
}
