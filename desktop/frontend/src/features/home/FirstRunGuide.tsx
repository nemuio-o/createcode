import { FolderPlus, Plus, Sparkles } from "lucide-react";
import { useI18n } from "../../i18n";

export function shouldShowFirstRunGuide(state: {
  connected: boolean;
  ready: boolean;
  projectView: boolean;
  editingHome: boolean;
  hasSections: boolean;
  hasWork: boolean;
}) {
  return state.connected && state.ready && !state.projectView && !state.editingHome && !state.hasSections && !state.hasWork;
}

export default function FirstRunGuide({ onAddProject, onCreateSection, onOpenProviderSetup, providerSetupNeeded = false }: {
  onAddProject: () => void;
  onCreateSection: () => void;
  onOpenProviderSetup?: () => void;
  providerSetupNeeded?: boolean;
}) {
  const { t } = useI18n();
  return <section className="first-run-guide" aria-labelledby="first-run-guide-title">
    <p className="first-run-guide-kicker">{t("Getting started", "はじめに")}</p>
    <h2 id="first-run-guide-title">{t("Choose where to work", "作業するフォルダを選びましょう")}</h2>
    <p>{t("Register an existing folder to browse it, or start a private thread. Its workspace is created when you send your first task.", "既存のフォルダを登録するか、新しいスレッドを始めましょう。専用の作業フォルダは最初のタスク送信時に作成されます。")}</p>
    <div className="first-run-guide-actions">
      <button type="button" className="secondary" onClick={onAddProject}><FolderPlus size={16} />{t("Add existing project", "既存のプロジェクトを追加")}</button>
      <button type="button" className="primary" onClick={onCreateSection}><Plus size={16} />{t("Create a private thread", "新しいスレッドを作成")}</button>
    </div>
    {providerSetupNeeded && onOpenProviderSetup && <div className="first-run-provider-setup">
      <p>{t("No server-level AI provider key is configured. Connect a provider before running a task, or use a project that supplies its own key.", "サーバーにAIプロバイダーのAPIキーが設定されていません。タスクを開始する前にプロバイダーを接続するか、独自のキーを設定したプロジェクトを選んでください。")}</p>
      <button type="button" className="text-button" onClick={onOpenProviderSetup}><Sparkles size={15} />{t("Connect an AI provider", "AIプロバイダーを接続")}</button>
    </div>}
  </section>;
}
