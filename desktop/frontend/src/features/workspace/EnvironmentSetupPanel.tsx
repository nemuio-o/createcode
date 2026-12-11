import { useEffect, useState } from "react";
import { RefreshCw } from "lucide-react";
import { items, query } from "../../api";
import { useI18n } from "../../i18n";

type SetupStep = { name: string; command: string };

export default function EnvironmentSetupPanel({ cwd, sessionID, canUseCommand, shellInput, onUseCommand }: {
  cwd: string;
  sessionID: string;
  canUseCommand: boolean;
  shellInput: string;
  onUseCommand: (command: string) => void;
}) {
  const { t } = useI18n();
  const [steps, setSteps] = useState<SetupStep[]>([]);
  const [state, setState] = useState<"loading" | "ready" | "error">("loading");
  const [error, setError] = useState("");
  const [refreshKey, setRefreshKey] = useState(0);
  const [stagedCommand, setStagedCommand] = useState("");
  const hasWorkspace = !!cwd.trim() && !!sessionID.trim();
  const shellInputEmpty = shellInput.length === 0;

  useEffect(() => {
    if (!hasWorkspace) {
      setSteps([]);
      setState("ready");
      setError("");
      return;
    }
    let active = true;
    setState("loading");
    setError("");
    void items<SetupStep>("/setup" + query({ cwd, sessionID }))
      .then((value) => {
        if (!active) return;
        setSteps(value.filter((step) => typeof step?.name === "string" && typeof step?.command === "string"));
        setState("ready");
      })
      .catch((reason: unknown) => {
        if (!active) return;
        setError(reason instanceof Error ? reason.message : String(reason));
        setState("error");
      });
    return () => { active = false; };
  }, [cwd, hasWorkspace, refreshKey, sessionID]);

  function stage(command: string) {
    onUseCommand(command);
    setStagedCommand(command);
  }

  return <section className="environment-setup" aria-labelledby="environment-setup-title">
    <header className="environment-setup-header">
      <div><h3 id="environment-setup-title">{t("Environment setup", "環境セットアップ")}</h3><p>{t("Detected install steps for this session workspace.", "このセッションの作業場所で検出した準備手順です。")}</p></div>
      <button type="button" className="icon" aria-label={t("Refresh setup steps", "準備手順を再検出")} disabled={state === "loading"} onClick={() => setRefreshKey((value) => value + 1)}><RefreshCw size={14} /></button>
    </header>
    {!hasWorkspace ? <p className="environment-setup-status" role="status">{t("Setup detection is available after this section has a workspace.", "このセクションに作業場所ができると、準備手順を確認できます。")}</p>
      : state === "loading" ? <p className="environment-setup-status" role="status">{t("Checking local setup files…", "環境ファイルを確認中…")}</p>
        : state === "error" ? <p className="field-error" role="alert">{error}</p>
          : steps.length === 0 ? <p className="environment-setup-status" role="status">{t("No dependency install steps were detected.", "依存関係のインストール手順は見つかりませんでした。")}</p>
            : <ul className="environment-setup-list">{steps.map((step, index) => <li key={`${step.name}:${step.command}:${index}`}>
              <div><strong>{step.name}</strong><code>{step.command}</code></div>
              {canUseCommand && <button type="button" className="secondary" disabled={!shellInputEmpty} onClick={() => stage(step.command)}>{t("Use in shell", "シェルに入力")}</button>}
            </li>)}</ul>}
    {steps.length > 0 && state === "ready" && <p className="environment-setup-note" role={stagedCommand ? "status" : undefined}>
      {stagedCommand && shellInput === stagedCommand ? t("Command placed in the shell input. Review it and send it yourself; it has not been run.", "コマンドをシェル入力欄に置きました。内容を確認して自分で送信してください。まだ実行されていません。")
        : canUseCommand && !shellInputEmpty ? t("Clear the shell input before placing a suggested command.", "提案コマンドを入力する前に、シェル入力欄の内容を消してください。")
        : t("Commands are suggestions only. They are never run automatically.", "表示するコマンドは提案です。自動では実行されません。")}
    </p>}
  </section>;
}
