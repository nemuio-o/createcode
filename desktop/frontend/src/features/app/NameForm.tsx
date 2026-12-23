import { useEffect, useRef, useState } from "react";
import { useI18n } from "../../i18n";

/** One field for the name of a thread, project or tab group: Enter saves, Escape cancels. */
export function NameForm({ label, initial, busy = false, error, required = true, saveLabel, onSave, onCancel }: {
  label: string; initial: string; busy?: boolean; error?: string; required?: boolean; saveLabel?: string;
  onSave: (name: string) => void; onCancel: () => void;
}) {
  const { t } = useI18n();
  const [value, setValue] = useState(initial);
  const input = useRef<HTMLInputElement | null>(null);
  useEffect(() => { input.current?.focus(); input.current?.select(); }, []);
  const save = () => { if (!busy) onSave(value.trim()); };
  return <div className="name-form">
    <label><span>{label}</span>
      <input ref={input} data-autofocus className="name-form-input" aria-label={label} value={value} maxLength={200} disabled={busy} aria-invalid={error ? true : undefined}
        onChange={(event) => setValue(event.target.value)}
        onKeyDown={(event) => {
          if (event.key === "Enter" && !event.nativeEvent.isComposing) { event.preventDefault(); save(); }
          else if (event.key === "Escape") { event.preventDefault(); event.stopPropagation(); onCancel(); }
        }} />
    </label>
    {error && <small role="alert" className="name-form-error">{error}</small>}
    <div className="name-form-actions">
      <button type="button" className="secondary" disabled={busy} onClick={onCancel}>{t("Cancel", "キャンセル")}</button>
      <button type="button" className="primary" disabled={busy || (required && !value.trim())} onClick={save}>{busy ? t("Saving…", "保存中…") : saveLabel ?? t("Save", "保存")}</button>
    </div>
  </div>;
}
