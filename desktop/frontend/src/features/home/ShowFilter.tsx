import { useI18n } from "../../i18n";
import type { ShowFilter as ShowFilterValue } from "./sessionStatus";

export type ShowFilterProps = {
  value: ShowFilterValue;
  onChange: (value: ShowFilterValue) => void;
  id?: string;
  className?: string;
  /** Compact: the visible "Show" label is hidden (still announced) so the control fits a narrow heading row. */
  compact?: boolean;
};

const options: Array<{ value: ShowFilterValue; english: string; japanese: string }> = [
  { value: "all", english: "All", japanese: "すべて" },
  { value: "approval", english: "Waiting for approval", japanese: "承認待ち" },
  { value: "error", english: "Errors", japanese: "エラー" },
  { value: "running", english: "Running", japanese: "実行中" },
  { value: "unread", english: "Unread", japanese: "未読" },
];

export default function ShowFilter({ value, onChange, id, className, compact }: ShowFilterProps) {
  const { t } = useI18n();
  return <label className={["show-filter", compact ? "show-filter--compact" : "", className ?? ""].filter(Boolean).join(" ")} data-active={value !== "all" || undefined}>
    <span className="show-filter-label">{t("Show", "表示")}</span>
    <select id={id} value={value} onChange={(event) => onChange(event.target.value as ShowFilterValue)}>
      {options.map((option) => <option key={option.value} value={option.value}>{t(option.english, option.japanese)}</option>)}
    </select>
  </label>;
}
