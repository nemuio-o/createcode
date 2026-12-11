import { useState } from "react";
import { Star, Trash2 } from "lucide-react";
import { useI18n } from "../../i18n";
import type { Project } from "../../api";

type HomeProjectActionsProps = {
  project: Project;
  disabled?: boolean;
  canRemove?: boolean;
  onSetFavorite: (path: string, favorite: boolean) => Promise<void>;
  onRemove: (path: string) => Promise<void>;
};

export default function HomeProjectActions({ project, disabled = false, canRemove = true, onSetFavorite, onRemove }: HomeProjectActionsProps) {
  const { t } = useI18n();
  const [busy, setBusy] = useState(false);
  const [confirming, setConfirming] = useState(false);
  const [error, setError] = useState("");
  const favorite = !!project.favorite;

  async function perform(action: () => Promise<void>, afterSuccess?: () => void) {
    if (busy || disabled) return;
    setBusy(true);
    setError("");
    try {
      await action();
      afterSuccess?.();
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : t("The project could not be updated.", "プロジェクトを更新できませんでした。"));
    } finally {
      setBusy(false);
    }
  }

  return <div className={`home-project-controls${confirming || error ? " is-expanded" : ""}`}>
    <div className="home-project-action-buttons">
      <button type="button" className="home-project-control-button" disabled={disabled || busy} aria-label={favorite ? t("Remove from favorites", "お気に入りから解除") : t("Add to favorites", "お気に入りに追加")} aria-pressed={favorite} title={favorite ? t("Remove from favorites", "お気に入りから解除") : t("Add to favorites", "お気に入りに追加")} onClick={() => void perform(() => onSetFavorite(project.path, !favorite))}>
        <Star size={14} fill={favorite ? "currentColor" : "none"} />
      </button>
      {canRemove && !confirming && <button type="button" className="home-project-control-button home-project-remove-trigger" disabled={disabled || busy} aria-label={t("Remove from project list", "プロジェクト一覧から削除")} title={t("Remove from project list", "プロジェクト一覧から削除")} onClick={() => { setError(""); setConfirming(true); }}><Trash2 size={14} /></button>}
    </div>
    {confirming && <div className="home-project-remove-confirm" role="group" aria-label={t("Confirm project removal", "プロジェクト削除の確認")}>
      <p>{t(`${project.name || project.path} will be removed from the project list. Its files and sessions will be kept.`, `${project.name || project.path}をプロジェクト一覧から削除します。ファイルとセッションは保持されます。`)}</p>
      <div className="home-project-remove-confirm-actions">
        <button type="button" className="danger home-project-remove-confirm-action" disabled={disabled || busy} onClick={() => void perform(() => onRemove(project.path), () => setConfirming(false))}>{t("Remove from list", "一覧から削除")}</button>
        <button type="button" className="home-project-remove-cancel" disabled={busy} onClick={() => { setConfirming(false); setError(""); }}>{t("Cancel", "キャンセル")}</button>
      </div>
    </div>}
    {error && <p className="home-project-action-error" role="alert">{error}</p>}
  </div>;
}
