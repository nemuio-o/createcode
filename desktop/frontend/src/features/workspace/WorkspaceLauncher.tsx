import { useEffect, useId, useRef, useState, type ReactNode } from "react";
import { FileCode2, Folder, Globe } from "lucide-react";
import { items, query } from "../../api";
import { useI18n } from "../../i18n";
import { isOwnOrigin, siteAddress } from "./siteTabs";

type Entry = { path: string; name: string; directory: boolean };
type Choice = { key: string; icon: ReactNode; label: string; detail?: string; run: () => void };

const SUGGESTION_DELAY_MS = 120;
const MAX_SUGGESTIONS = 12;
const splitPath = (typed: string) => {
  const at = Math.max(typed.lastIndexOf("/"), typed.lastIndexOf("\\"));
  return { folder: at < 0 ? "" : typed.slice(0, at), name: typed.slice(at + 1) };
};

/** What a new tab shows: a field for a file or a site, and the panels that are not open yet. */
export default function WorkspaceLauncher({ server, cwd, sessionID, panels, focus, onFile, onSite }: {
  server: string; cwd: string; sessionID: string;
  panels: readonly Choice[];
  /** Put the cursor in the field when it appears (a tab opened with +, not the panel's first view). */
  focus: boolean;
  onFile: (path: string) => void;
  onSite: (address: string) => void;
}) {
  const { t } = useI18n();
  const [typed, setTyped] = useState("");
  const [found, setFound] = useState<{ folder: string; entries: Entry[] } | null>(null);
  const field = useRef<HTMLInputElement>(null);
  const fieldID = useId();
  useEffect(() => { if (focus) field.current?.focus(); }, [focus]);
  const text = typed.trim();
  const { folder, name } = splitPath(text);
  const address = siteAddress(text);
  const own = !!address && isOwnOrigin(address, [server, window.location.origin]);
  const wantsFiles = !!cwd && !!text && !/^[a-z][a-z0-9+.-]*:\/\//i.test(text);
  useEffect(() => {
    if (!wantsFiles) return;
    let current = true;
    const timer = window.setTimeout(() => {
      void items<Entry>("/fs/tree" + query({ cwd, path: folder, sessionID, limit: "200" }))
        .then((entries) => { if (current) setFound({ folder, entries }); })
        .catch(() => { if (current) setFound({ folder, entries: [] }); });
    }, SUGGESTION_DELAY_MS);
    return () => { current = false; window.clearTimeout(timer); };
  }, [wantsFiles, folder, cwd, sessionID]);

  const files: Choice[] = wantsFiles && found?.folder === folder
    ? found.entries.filter((entry) => entry.name.toLowerCase().includes(name.toLowerCase())).slice(0, MAX_SUGGESTIONS).map((entry) => ({
      key: entry.path, label: entry.name, detail: entry.directory ? t("Folder", "フォルダ") : undefined,
      icon: entry.directory ? <Folder size={15} /> : <FileCode2 size={15} />,
      run: () => { if (entry.directory) { setTyped(`${entry.path}/`); field.current?.focus(); } else onFile(entry.path); },
    })) : [];
  const site: Choice[] = address && !own ? [{ key: "site", icon: <Globe size={15} />, label: address, detail: t("Site", "サイト"), run: () => onSite(address) }] : [];
  // What was typed exactly wins over what merely contains it.
  const exact = files.find((choice) => choice.label.toLowerCase() === name.toLowerCase());
  const choices = text ? [...(exact ? [exact] : []), ...site, ...files.filter((choice) => choice !== exact)] : panels;
  const submit = () => {
    if (!text) return;
    if (choices.length) choices[0].run();
    else if (wantsFiles) onFile(text);
  };
  return <div className="workspace-launcher">
    <form onSubmit={(event) => { event.preventDefault(); submit(); }}>
      <label className="sr-only" htmlFor={fieldID}>{cwd ? t("File or site address", "ファイルまたはサイトのアドレス") : t("Site address", "サイトのアドレス")}</label>
      <input id={fieldID} ref={field} value={typed} autoComplete="off" spellCheck={false} onChange={(event) => setTyped(event.target.value)}
        placeholder={cwd ? t("File path or site address", "ファイルのパス、またはサイトのアドレス") : t("Site address, such as localhost:5173", "サイトのアドレス（例: localhost:5173）")} />
    </form>
    {own && <p role="status">{t("CreateCode itself cannot be opened in a tab.", "CreateCode 自身はタブで開けません。")}</p>}
    {choices.length > 0 && <ul aria-label={text ? t("Matches", "候補") : t("Panels", "パネル")}>{choices.map((choice) => <li key={choice.key}>
      <button type="button" onClick={choice.run}>{choice.icon}<span>{choice.label}</span>{choice.detail && <small>{choice.detail}</small>}</button>
    </li>)}</ul>}
    {!!text && !choices.length && !own && <p>{wantsFiles ? t("No match. Press Enter to open this path.", "候補がありません。Enter でこのパスを開きます。") : t("Enter an http or https address.", "http か https のアドレスを入れてください。")}</p>}
    {!cwd && !text && <p>{t("Select a project or open a thread to see files and changes.", "ファイルと変更は、プロジェクトかスレッドを開くと使えます。")}</p>}
  </div>;
}
