import { useI18n } from "../../i18n";
import type { CloseMode } from "./closeBehavior";

export type CloseBehaviorSettingProps = {
  mode: CloseMode;
  onChange: (mode: CloseMode) => void;
  nativeAvailable: boolean;
};

/**
 * Radio group for what closing the window does. Outside the desktop shell the
 * choice has no effect, so it is shown disabled with an explanation.
 */
export function CloseBehaviorSetting({ mode, onChange, nativeAvailable }: CloseBehaviorSettingProps) {
  const { t } = useI18n();
  return (
    <fieldset className="close-behavior" aria-label={t("When you close the window", "ウィンドウを閉じたとき")}>
      <legend>{t("When you close the window", "ウィンドウを閉じたとき")}</legend>
      <label className="close-behavior-option">
        <input
          type="radio"
          name="close-behavior"
          value="quit"
          checked={mode === "quit"}
          disabled={!nativeAvailable}
          onChange={() => onChange("quit")}
        />
        <span className="close-behavior-text">
          <span className="close-behavior-label">{t("Quit CreateCode", "CreateCodeを終了")}</span>
          <span className="close-behavior-hint">
            {t(
              "Closing the window stops CreateCode. If a Run is still working, you are asked first.",
              "ウィンドウを閉じるとCreateCodeを終了します。Runが実行中の場合は、先に確認します。",
            )}
          </span>
        </span>
      </label>
      <label className="close-behavior-option">
        <input
          type="radio"
          name="close-behavior"
          value="tray"
          checked={mode === "tray"}
          disabled={!nativeAvailable}
          onChange={() => onChange("tray")}
        />
        <span className="close-behavior-text">
          <span className="close-behavior-label">{t("Keep running in the system tray", "システムトレイに残して実行を続ける")}</span>
          <span className="close-behavior-hint">
            {t(
              "Closing the window hides it. Runs keep going and notifications still arrive. Open or quit CreateCode from the tray icon.",
              "ウィンドウを閉じると非表示になります。Runは実行を続け、通知も届きます。トレイアイコンからCreateCodeを開くか終了できます。",
            )}
          </span>
        </span>
      </label>
      {!nativeAvailable && (
        <p className="close-behavior-unavailable">{t("Available in the desktop app.", "デスクトップアプリで利用できます。")}</p>
      )}
    </fieldset>
  );
}
