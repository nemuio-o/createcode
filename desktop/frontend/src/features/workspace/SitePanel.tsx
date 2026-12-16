import { useEffect, useState } from "react";
import { ExternalLink, RefreshCw } from "lucide-react";
import { openExternalURL } from "../../externalURL";
import { useI18n } from "../../i18n";
import { isOwnOrigin, siteAddress, siteHost } from "./siteTabs";

/** A web page in a tab. It stays loaded while another tab is in front. */
export default function SitePanel({ address, server, hidden, onNavigate }: { address: string; server: string; hidden: boolean; onNavigate: (address: string) => void }) {
  const { t } = useI18n();
  const [typed, setTyped] = useState(address);
  const [loads, setLoads] = useState(0);
  /** CreateCode served to a browser forbids embedded pages (its content security policy); the desktop app allows them. */
  const [forbidden, setForbidden] = useState(false);
  useEffect(() => {
    const stopped = (event: SecurityPolicyViolationEvent) => { if (event.effectiveDirective === "frame-src") setForbidden(true); };
    document.addEventListener("securitypolicyviolation", stopped);
    return () => document.removeEventListener("securitypolicyviolation", stopped);
  }, []);
  const next = siteAddress(typed);
  const own = [server, window.location.origin];
  const blocked = isOwnOrigin(address, own);
  const refused = !next || isOwnOrigin(next, own);
  return <div className="site-panel" hidden={hidden}>
    <form onSubmit={(event) => { event.preventDefault(); if (refused) return; if (next === address) setLoads((value) => value + 1); else onNavigate(next); }}>
      <button type="button" className="icon" aria-label={t("Reload page", "ページを再読み込み")} title={t("Reload page", "ページを再読み込み")} onClick={() => setLoads((value) => value + 1)}><RefreshCw size={14} aria-hidden="true" /></button>
      <input aria-label={t("Address", "アドレス")} aria-invalid={refused || undefined} value={typed} autoComplete="off" spellCheck={false} onChange={(event) => setTyped(event.target.value)} />
      <button type="button" className="icon" aria-label={t("Open in the browser", "ブラウザで開く")} title={t("Open in the browser", "ブラウザで開く")} onClick={() => openExternalURL(address)}><ExternalLink size={14} aria-hidden="true" /></button>
    </form>
    <p role={forbidden ? "status" : undefined}>{forbidden
      ? t("Sites can be shown here only in the desktop app. Open this one in the browser.", "サイトをここに表示できるのはデスクトップ版だけです。ブラウザで開いてください。")
      : t("Some sites do not allow being shown here. Open those in the browser.", "ここでの表示を許していないサイトは、ブラウザで開いてください。")}</p>
    {!blocked && !forbidden && <iframe key={loads} src={address} title={siteHost(address)} referrerPolicy="no-referrer" sandbox="allow-scripts allow-same-origin allow-forms allow-popups allow-popups-to-escape-sandbox" />}
  </div>;
}
