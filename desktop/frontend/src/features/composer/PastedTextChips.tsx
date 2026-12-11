import { ChevronDown, ChevronUp, X } from "lucide-react";
import { useI18n } from "../../i18n";
import type { PasteFold } from "./pasteFold";

/** Folded-paste chips: each long paste shows as one chip with Expand/Collapse
 *  and Remove. Expanded means the full text currently sits in the draft. */
export function PastedTextChips({
  folds,
  isCollapsed,
  onExpand,
  onCollapse,
  onRemove,
}: {
  folds: PasteFold[];
  isCollapsed: (fold: PasteFold) => boolean;
  onExpand: (fold: PasteFold) => void;
  onCollapse: (fold: PasteFold) => void;
  onRemove: (fold: PasteFold) => void;
}) {
  const { t } = useI18n();
  if (!folds.length) return null;
  return (
    <div className="composer-paste-chips" role="group" aria-label={t("Folded pasted text", "折りたたんだ貼り付け")}>
      {folds.map((fold, index) => {
        const collapsed = isCollapsed(fold);
        return (
          <span className="composer-paste-chip" key={`${fold.token}:${index}`}>
            <span className="composer-paste-label">
              {t(`Pasted text · ${fold.lines} lines`, `貼り付けたテキスト · ${fold.lines}行`)}
            </span>
            <button
              type="button"
              className="composer-paste-toggle"
              aria-expanded={!collapsed}
              title={collapsed
                ? t("Show the full pasted text in the message box", "貼り付けた全文を入力欄に表示")
                : t("Fold the pasted text again", "貼り付けたテキストを再び折りたたむ")}
              onClick={() => (collapsed ? onExpand(fold) : onCollapse(fold))}
            >
              {collapsed ? <ChevronDown size={13} aria-hidden="true" /> : <ChevronUp size={13} aria-hidden="true" />}
              {collapsed ? t("Expand", "展開") : t("Collapse", "折りたたむ")}
            </button>
            <button
              type="button"
              className="composer-paste-remove"
              aria-label={t("Remove pasted text", "貼り付けたテキストを削除")}
              title={t("Remove this pasted text", "この貼り付けを削除")}
              onClick={() => onRemove(fold)}
            >
              <X size={13} aria-hidden="true" />
            </button>
          </span>
        );
      })}
    </div>
  );
}
