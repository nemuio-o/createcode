import { useCallback, useEffect, useRef, useState } from "react";
import { Check, Play, RefreshCw, TriangleAlert, X } from "lucide-react";
import { json, query } from "../../api";
import { useI18n } from "../../i18n";

const message = (error: unknown) => (error instanceof Error ? error.message : String(error));

type WorkflowSummary = { name: string; steps: string[] | null };
type StepState = "passed" | "failed" | "not-run" | "unknown";
type RunView = { status: "running" } | { status: "done"; ok: boolean; note: string; steps: StepState[]; runID: string; sessionID: string };

/** Splits the server's "step N (cmd) failed: output" detail into per-step results. */
function runFailure(steps: string[], detail: string): StepState[] {
  for (let index = 0; index < steps.length; index++) {
    const prefix = `step ${index + 1} (${steps[index]}) failed: `;
    if (detail.startsWith(prefix))
      return steps.map((_, at) => (at < index ? "passed" : at === index ? "failed" : "not-run"));
  }
  return steps.map(() => "unknown");
}

/** Templates and workflows from the workspace, with a run action for workflows. */
export default function WorkflowsPanel({
  cwd,
  sessionID,
  version,
  visible,
  onOpenSession,
}: {
  cwd: string;
  sessionID: string;
  version: number;
  visible: boolean;
  onOpenSession?: (sessionID: string) => void;
}) {
  const { t } = useI18n();
  const [templates, setTemplates] = useState<string[] | null>(null);
  const [templateError, setTemplateError] = useState("");
  const [openTemplate, setOpenTemplate] = useState("");
  const [bodies, setBodies] = useState<Record<string, string>>({});
  const [workflows, setWorkflows] = useState<WorkflowSummary[] | null>(null);
  const [workflowError, setWorkflowError] = useState("");
  const [runs, setRuns] = useState<Record<string, RunView>>({});
  const [error, setError] = useState("");
  const token = useRef(0);

  const load = useCallback(async () => {
    if (!cwd) return;
    const mine = ++token.current;
    const live = () => mine === token.current;
    setError("");
    setTemplateError("");
    setWorkflowError("");
    const [templateResult, workflowResult] = await Promise.allSettled([
      json<{ items: string[] | null }>("/templates" + query({ cwd, sessionID })),
      json<{ items: string[] | null }>("/workflows" + query({ cwd, sessionID })),
    ]);
    if (!live()) return;
    if (templateResult.status === "fulfilled") setTemplates(templateResult.value.items || []);
    else { setTemplates([]); setTemplateError(message(templateResult.reason)); }
    if (workflowResult.status === "fulfilled") {
      const names = workflowResult.value.items || [];
      setWorkflows(names.map((name) => ({ name, steps: null })));
      const loaded = await Promise.allSettled(
        names.map((name) => json<{ steps?: string[] | null }>(`/workflows/${encodeURIComponent(name)}` + query({ cwd, sessionID }))),
      );
      if (!live()) return;
      setWorkflows(names.map((name, index) => {
        const result = loaded[index];
        const steps = result.status === "fulfilled" && Array.isArray(result.value.steps) ? result.value.steps : [];
        return { name, steps };
      }));
    } else {
      setWorkflows([]);
      setWorkflowError(message(workflowResult.reason));
    }
  }, [cwd, sessionID]);

  useEffect(() => {
    token.current++;
    setTemplates(null);
    setWorkflows(null);
    setOpenTemplate("");
    setBodies({});
    setRuns({});
    setError("");
    setTemplateError("");
    setWorkflowError("");
  }, [cwd]);

  useEffect(() => {
    if (visible !== false && cwd) void load();
  }, [visible, version, cwd, load]);

  async function openBody(name: string) {
    if (bodies[name] !== undefined) {
      setOpenTemplate((value) => (value === name ? "" : name));
      return;
    }
    setError("");
    try {
      const value = await json<{ body?: string }>(`/templates/${encodeURIComponent(name)}` + query({ cwd, sessionID }));
      setBodies((current) => ({ ...current, [name]: value.body || "" }));
      setOpenTemplate(name);
    } catch (reason) {
      setError(message(reason));
    }
  }

  async function run(workflow: WorkflowSummary) {
    const steps = workflow.steps || [];
    if (runs[workflow.name]?.status === "running") return;
    setRuns((current) => ({ ...current, [workflow.name]: { status: "running" } }));
    setError("");
    try {
      const result = await json<{ ran?: number; runID?: string; sessionID?: string }>(
        `/workflows/${encodeURIComponent(workflow.name)}/run` + query({ cwd, sessionID }),
        "POST",
        { confirm: true },
      );
      setRuns((current) => ({
        ...current,
        [workflow.name]: {
          status: "done",
          ok: true,
          steps: steps.map(() => "passed"),
          note: t(`All ${result?.ran ?? steps.length} step(s) passed. Output is only returned for a failing step.`, `${result?.ran ?? steps.length}ステップすべて成功しました。出力は失敗したステップのみ返されます。`),
          runID: result?.runID || "",
          sessionID: result?.sessionID || "",
        },
      }));
    } catch (reason) {
      const detail = message(reason);
      const stepsState = runFailure(steps, detail);
      const located = stepsState.some((state) => state === "failed");
      setRuns((current) => ({
        ...current,
        [workflow.name]: {
          status: "done",
          ok: false,
          steps: stepsState,
          note: located ? "" : detail || t("The run failed.", "実行に失敗しました。"),
          runID: "",
          sessionID: "",
        },
      }));
    }
  }

  return (
    <section className="work-pane workflows-pane" aria-labelledby="workflows-pane-title">
      <div className="pane-heading">
        <h2 id="workflows-pane-title">{t("Workflows", "ワークフロー")}</h2>
        <span>{workflows ? String(workflows.length) : ""}</span>
        <button type="button" className="icon" aria-label={t("Refresh workflows", "ワークフローを更新")} disabled={!cwd} onClick={() => void load()}>
          <RefreshCw size={14} />
        </button>
      </div>
      {error && <p className="field-error" role="alert">{error}</p>}
      {!cwd && <p className="subtle">{t("Choose a workspace to view its templates and workflows.", "テンプレートとワークフローを表示する作業場所を選択してください。")}</p>}

      {cwd && (
        <>
          <h3 className="work-pane-heading">{t("Templates", "テンプレート")}</h3>
          {templateError && <p className="field-error">{templateError}</p>}
          {templates === null ? (
            <p className="subtle" role="status">{t("Loading templates…", "テンプレートを読み込み中…")}</p>
          ) : templates.length === 0 ? (
            <p className="subtle">{t("No templates in this workspace.", "この作業場所にテンプレートはありません。")}</p>
          ) : (
            <ul className="work-pane-list">
              {templates.map((name) => (
                <li key={name}>
                  <details className="work-pane-disclosure" open={openTemplate === name} onToggle={(event) => { if (event.currentTarget.open && openTemplate !== name) void openBody(name); }}>
                    <summary>{name}</summary>
                    <pre className="work-pane-preview">{bodies[name] ?? t("Loading…", "読み込み中…")}</pre>
                  </details>
                </li>
              ))}
            </ul>
          )}

          <h3 className="work-pane-heading">{t("Saved workflows", "保存されたワークフロー")}</h3>
          <p className="capability-note">
            <TriangleAlert size={12} aria-hidden="true" /> {t("A workflow runs its commands in the server's working folder.", "ワークフローはサーバーの作業フォルダーでコマンドを実行します。")}
          </p>
          {workflowError && <p className="field-error">{workflowError}</p>}
          {workflows === null ? (
            <p className="subtle" role="status">{t("Loading workflows…", "ワークフローを読み込み中…")}</p>
          ) : workflows.length === 0 ? (
            <p className="subtle">{t("No workflows in this workspace.", "この作業場所にワークフローはありません。")}</p>
          ) : (
            <ul className="work-pane-list">
              {workflows.map((workflow) => {
                const view = runs[workflow.name];
                const running = view?.status === "running";
                const done = view?.status === "done" ? view : null;
                const steps = workflow.steps || [];
                return (
                  <li key={workflow.name} className="work-pane-card">
                    <div className="work-pane-card-head">
                      <strong>{workflow.name}</strong>
                      <small>
                        {workflow.steps === null
                          ? t("Loading steps…", "ステップを読み込み中…")
                          : steps.length === 1 ? t("1 step", "1ステップ") : t(`${steps.length} steps`, `${steps.length}ステップ`)}
                      </small>
                      {done && (
                        <span className={`work-pane-badge ${done.ok ? "is-ok" : "is-error"}`} role="status">
                          {done.ok ? t("Passed", "成功") : t("Failed", "失敗")}
                        </span>
                      )}
                    </div>
                    {steps.length > 0 && (
                      <ol className="work-pane-steps">
                        {steps.map((step, index) => {
                          const state = done?.steps[index];
                          return (
                            <li key={index} className={state ? `is-${state}` : running ? "is-running" : ""}>
                              <span className="work-pane-step-mark" aria-hidden="true">
                                {state === "passed" ? <Check size={11} /> : state === "failed" ? <X size={11} /> : index + 1}
                              </span>
                              <code>{step}</code>
                              {state && <span className="work-pane-sr">{state === "passed" ? t(" passed", " 成功") : state === "failed" ? t(" failed", " 失敗") : t(" not run", " 未実行")}</span>}
                            </li>
                          );
                        })}
                      </ol>
                    )}
                    {running && <p className="subtle" role="status">{t("Running… (stops after 2 minutes)", "実行中…（2分で停止）")}</p>}
                    {done?.note && <p className={done.ok ? "subtle" : "work-pane-note-error"} role="status">{done.note}</p>}
                    <div className="work-pane-actions">
                      <button type="button" className="secondary" disabled={running || !steps.length} onClick={() => void run(workflow)}>
                        <Play size={12} aria-hidden="true" /> {running ? t("Running…", "実行中…") : t("Run", "実行")}
                      </button>
                      {done?.runID && <small className="work-pane-run-id">{t(`Run ${done.runID}`, `実行 ${done.runID}`)}</small>}
                      {done?.sessionID && onOpenSession && (
                        <button type="button" className="text-button" onClick={() => onOpenSession(done.sessionID)}>
                          {t("Open session", "セッションを開く")}
                        </button>
                      )}
                    </div>
                  </li>
                );
              })}
            </ul>
          )}
        </>
      )}
    </section>
  );
}
