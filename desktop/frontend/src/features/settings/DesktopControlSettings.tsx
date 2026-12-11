import { useEffect, useState } from "react";
import { X } from "lucide-react";
import { useI18n } from "../../i18n";
import {
  behaviourChanges,
  cleanList,
  listAdd,
  listRemove,
  listUpdate,
} from "./behaviourModel";
import { useBehaviourSettings } from "./useBehaviourSettings";

/**
 * Keep-awake and desktop control. Both default to off. Desktop control is a
 * two-part switch: the feature itself plus an explicit allow-list of apps, and
 * even then every action still asks for approval.
 */
export function DesktopControlSettings() {
  const { t } = useI18n();
  const settings = useBehaviourSettings("");
  const [keepAwake, setKeepAwake] = useState(false);
  const [desktopControl, setDesktopControl] = useState(false);
  const [apps, setApps] = useState<string[]>([]);
  const [initialised, setInitialised] = useState(false);

  useEffect(() => {
    if (!settings.snapshot || initialised) return;
    setKeepAwake(settings.snapshot.value.keepAwake);
    setDesktopControl(settings.snapshot.value.desktopControl);
    setApps(cleanList(settings.snapshot.value.desktopAllowedApps));
    setInitialised(true);
  }, [settings.snapshot, initialised]);

  const payload = settings.snapshot
    ? behaviourChanges(settings.snapshot.value, {
        ...settings.snapshot.value,
        keepAwake,
        desktopControl,
        desktopAllowedApps: apps,
      })
    : {};
  const dirty = Object.keys(payload).length > 0;
  const noApps = desktopControl && cleanList(apps).length === 0;

  async function save() {
    if (settings.saving || !settings.snapshot) return;
    await settings.save(behaviourChanges(settings.snapshot.value, {
      ...settings.snapshot.value,
      keepAwake,
      desktopControl,
      desktopAllowedApps: apps,
    }));
  }

  function discard() {
    if (!settings.snapshot) return;
    setKeepAwake(settings.snapshot.value.keepAwake);
    setDesktopControl(settings.snapshot.value.desktopControl);
    setApps(cleanList(settings.snapshot.value.desktopAllowedApps));
  }

  const statusText = (() => {
    if (settings.saveError === "conflict") return t("Settings changed elsewhere. The latest values were loaded; review them before saving again.", "設定が別の場所で変更されています。最新の値を読み込みました。確認してから保存してください。");
    if (settings.saveError) return settings.saveError;
    if (settings.notice === "saved") return t("Saved.", "保存しました。");
    return "";
  })();

  return (
    <section className="settings-phase4" aria-label={t("Desktop control", "デスクトップ操作")}>
      <h3>{t("This computer", "このコンピューター")}</h3>

      {settings.loading && <p className="phase4-status" role="status">{t("Loading settings…", "設定を読み込み中…")}</p>}
      {settings.loadError && (
        <div role="alert" className="field-error">
          <p>{t("Could not load these settings.", "この設定を読み込めませんでした。")} {settings.loadError}</p>
          <button type="button" className="secondary" onClick={settings.reload}>{t("Retry loading", "再読み込み")}</button>
        </div>
      )}

      {!settings.loading && !settings.loadError && (
        <form onSubmit={(event) => { event.preventDefault(); void save(); }}>
          <label className="check-label">
            <input
              type="checkbox"
              checked={keepAwake}
              disabled={!settings.canEdit || settings.saving}
              onChange={(event) => setKeepAwake(event.target.checked)}
            />
            {t("Keep the computer awake while runs are active", "実行中はコンピューターをスリープさせない")}
          </label>
          <p className="phase4-status">{t("Off by default. Sleep is blocked only while a run is working, never when idle.", "初期値はオフです。スリープを防ぐのは実行中だけで、待機中は防ぎません。")}</p>

          <h4>{t("Desktop control", "デスクトップ操作")}</h4>
          <div className="phase4-warning" role="note">
            <p>
              {t(
                "Windows only, and off by default. When enabled, the agent can click and type in the apps you list below. Every action still asks for your approval, and apps not on the list are refused.",
                "Windows専用で、初期値はオフです。有効にすると、下に挙げたアプリでエージェントがクリックや入力を行えます。どの操作も承認が必要で、一覧にないアプリは拒否されます。",
              )}
            </p>
          </div>
          <label className="check-label">
            <input
              type="checkbox"
              checked={desktopControl}
              disabled={!settings.canEdit || settings.saving}
              onChange={(event) => setDesktopControl(event.target.checked)}
            />
            {t("Allow the desktop tool for the apps listed below", "下のアプリでデスクトップ操作ツールを許可する")}
          </label>

          <h4>{t("Allowed apps", "許可するアプリ")}</h4>
          <p className="phase4-status">{t("List one executable name per row, for example notepad or calc. Leave the list empty to keep the tool off.", "1行に1つの実行ファイル名を指定します（例: notepad、calc）。空のままにするとツールは無効です。")}</p>
          <div className="phase4-rows">
            {apps.map((value, index) => (
              <div className="phase4-row" key={index}>
                <input
                  type="text"
                  spellCheck={false}
                  autoComplete="off"
                  aria-label={t(`Allowed app ${index + 1}`, `許可するアプリ ${index + 1}`)}
                  placeholder="notepad"
                  value={value}
                  disabled={!settings.canEdit || settings.saving}
                  onChange={(event) => setApps((current) => listUpdate(current, index, event.target.value))}
                />
                <button
                  type="button"
                  className="phase4-remove"
                  aria-label={t(`Remove allowed app ${index + 1}`, `許可するアプリ ${index + 1} を削除`)}
                  disabled={!settings.canEdit || settings.saving}
                  onClick={() => setApps((current) => listRemove(current, index))}
                >
                  <X size={14} aria-hidden="true" />
                </button>
              </div>
            ))}
          </div>
          {noApps && <p className="phase4-status">{t("No apps are listed yet, so the desktop tool stays unavailable even though it is enabled.", "アプリが未登録のため、有効にしてもデスクトップ操作ツールは利用できません。")}</p>}
          <div className="phase4-actions">
            <button type="button" className="phase4-add" disabled={!settings.canEdit || settings.saving} onClick={() => setApps((current) => listAdd(current))}>
              {t("Add app", "アプリを追加")}
            </button>
            <button type="submit" className="primary" disabled={!settings.canEdit || settings.saving || !dirty}>
              {settings.saving ? t("Saving…", "保存中…") : t("Save", "保存")}
            </button>
            <button type="button" disabled={!dirty || settings.saving} onClick={discard}>{t("Discard changes", "変更を取り消す")}</button>
          </div>
          {statusText && <p className="phase4-status" role={settings.saveError ? "alert" : "status"}>{statusText}</p>}
        </form>
      )}
    </section>
  );
}
