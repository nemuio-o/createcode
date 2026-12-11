import { useEffect, useState } from "react";
import { json, type RunLimits } from "../../api";
import { useI18n } from "../../i18n";

/** Minutes offered for the wall-clock limit; 0 follows the server default. */
export const RUN_TIME_LIMIT_CHOICES = [0, 15, 30, 60, 120, 240] as const;

export function isRunTimeLimit(value: unknown): value is number {
  return typeof value === "number" && (RUN_TIME_LIMIT_CHOICES as readonly number[]).includes(value);
}

/** The prompt body field: 0 asks the server to apply its own default. */
export function runTimeoutSeconds(minutes: number): number {
  return isRunTimeLimit(minutes) ? minutes * 60 : 0;
}

function serverDefaultText(limits: RunLimits | null | undefined, t: (en: string, ja: string) => string): string {
  if (limits === undefined) return "";
  if (limits === null) return t("The server default is not available.", "サーバーの既定値を取得できません。");
  if (!limits.defaultTimeoutSeconds) return t("The server sets no limit.", "サーバーの既定は上限なしです。");
  const minutes = Math.round(limits.defaultTimeoutSeconds / 60);
  return t(`The server default is ${minutes} minutes.`, `サーバーの既定は${minutes}分です。`);
}

/**
 * Settings field for how long one run may work before it stops on its own.
 * A run stopped by the limit can be retried from the step it reached.
 */
export default function RunTimeLimitSettings({ value, onChange }: { value: number; onChange: (minutes: number) => void }) {
  const { t } = useI18n();
  const [limits, setLimits] = useState<RunLimits | null | undefined>(undefined);
  useEffect(() => {
    let live = true;
    json<RunLimits>("/runs/limits")
      .then((next) => { if (live) setLimits(next); })
      .catch(() => { if (live) setLimits(null); });
    return () => { live = false; };
  }, []);
  return (
    <section className="settings-section" aria-labelledby="run-time-limit-heading">
      <h3 id="run-time-limit-heading">{t("Run time limit", "実行の時間上限")}</h3>
      <label className="settings-field">
        <span>{t("Stop a run after", "実行を止めるまでの時間")}</span>
        <select value={value} onChange={(event) => onChange(Number(event.currentTarget.value))}>
          {RUN_TIME_LIMIT_CHOICES.map((minutes) => (
            <option key={minutes} value={minutes}>
              {minutes === 0 ? t("Server default", "サーバーの既定") : minutes < 60 ? t(`${minutes} minutes`, `${minutes}分`) : t(`${minutes / 60} hour(s)`, `${minutes / 60}時間`)}
            </option>
          ))}
        </select>
      </label>
      <p className="subtle">
        {serverDefaultText(limits, t)} {t("A run stopped by the limit keeps its changes and can be retried from the failed step.", "上限で止まった実行は変更を残し、失敗した手順から再試行できます。")}
      </p>
    </section>
  );
}
