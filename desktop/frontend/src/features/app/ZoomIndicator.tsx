import { useI18n } from "../../i18n";
import { zoomPercent } from "./zoom";
if (typeof document !== "undefined") void import("./app.css").catch(() => {});

/**
 * A brief, non-blocking readout of the new zoom level. `level` is null when
 * nothing changed recently; the caller clears it after a short delay.
 */
export default function ZoomIndicator({ level }: { level: number | null }) {
  const { t } = useI18n();
  if (level === null) return null;
  return (
    <div className="app-zoom-status" role="status" aria-live="polite">
      {t(`Zoom ${zoomPercent(level)}`, `拡大率 ${zoomPercent(level)}`)}
    </div>
  );
}
