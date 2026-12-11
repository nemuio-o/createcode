import type { GoalPlanDraft } from "./goalPlan";
import { goalPlanError } from "./goalPlan";
import { useI18n } from "../../i18n";

type Props = {
  value: GoalPlanDraft;
  disabled?: boolean;
  lockedByRun?: boolean;
  collapsible?: boolean;
  onChange: (value: GoalPlanDraft) => void;
};

export function hasGoalPlanContent(value: GoalPlanDraft) {
  return !!value.goal.trim() || !!value.done.trim() || value.autoContinue;
}

export function GoalPlanFields({ value, disabled = false, lockedByRun = false, collapsible = true, onChange }: Props) {
  const { t } = useI18n();
  const error = goalPlanError(value);

  const body = <div className="goal-plan-body">
    <label className="goal-plan-field">
      <span>{t("Goal", "目標")}</span>
      <textarea
        aria-label="Goal"
        rows={2}
        disabled={disabled}
        value={value.goal}
        onChange={(event) => onChange({ ...value, goal: event.target.value })}
        placeholder={t("Describe the result to reach", "達成する内容を入力")}
      />
    </label>
    <label className="goal-plan-field">
      <span>{t("Completion check command", "完了判定コマンド")}</span>
      <input
        aria-label="Completion check command"
        type="text"
        disabled={disabled}
        value={value.done}
        onChange={(event) => onChange({ ...value, done: event.target.value })}
        placeholder={t("For example: if exist dist\\app.exe (exit /b 0) else (exit /b 1)", "例: if exist dist\\app.exe (exit /b 0) else (exit /b 1)")}
      />
      <small>{t("Runs as a shell command from the workspace after each response. It has the app's normal OS permissions and does not ask for tool approval; direct external paths are rejected, but this is not a sandbox. Use only checks you trust. Exit code 0 means complete.", "各応答後、作業フォルダをカレントディレクトリとしてシェル実行します。アプリと同じOS権限で動き、ツール承認は求めません。直接指定された作業フォルダ外のパスは拒否しますが、サンドボックスではありません。信頼できる判定コマンドだけを指定してください。終了コード0なら完了と判定します。")}</small>
    </label>
    <label className="goal-plan-auto">
      <input
        aria-label="Automatic continuation"
        type="checkbox"
        disabled={disabled}
        checked={value.autoContinue}
        onChange={(event) => onChange({ ...value, autoContinue: event.target.checked })}
      />
      <span>{t("Continue automatically when the check fails", "判定に失敗したら自動で続行")}</span>
    </label>
    <label className="goal-plan-field goal-plan-turns">
      <span>{t("Maximum turns", "最大ターン数")}</span>
      <input
        aria-label="Maximum turns"
        type="number"
        min={2}
        max={100}
        step={1}
        disabled={disabled || !value.autoContinue}
        value={value.maxTurns}
        onChange={(event) => onChange({ ...value, maxTurns: event.target.value })}
      />
    </label>
    {error && <p className="goal-plan-error" role="alert">
      {error === "goal-required" ? t("Enter a goal before enabling automatic continuation.", "自動続行するには目標を入力してください。") : error === "completion-required" ? t("Enter a completion check command before enabling automatic continuation.", "自動続行するには完了判定コマンドを入力してください。") : t("Choose between 2 and 100 turns.", "ターン数は2〜100で指定してください。")}
    </p>}
    {lockedByRun && <p className="goal-plan-note">{t("These settings apply to a new run. The current run cannot be changed.", "この設定は新しいRunから適用されます。実行中のRunは変更できません。")}</p>}
  </div>;

  if (!collapsible) {
    return <section className="goal-plan-fields" aria-label={t("Goal and automatic continuation", "目標と自動継続")}>{body}</section>;
  }

  return (
    <details className="goal-plan-fields">
      <summary>{t("Goal and automatic continuation", "目標と自動継続")}</summary>
      {body}
    </details>
  );
}
