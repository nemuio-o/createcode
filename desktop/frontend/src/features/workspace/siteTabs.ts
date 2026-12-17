/** Endings read as a site when no scheme is typed. Ones that are also file endings (.md, .rs, .sh, .py) are left out. */
const SITE_ENDINGS = new Set(["com", "org", "net", "dev", "io", "app", "jp", "ai", "edu", "gov", "co", "uk", "de", "fr"]);
const LOCAL_HOST = /^(localhost|127\.0\.0\.1|\[::1\]|[\w-]+\.localhost)$/i;

/** The address to open for what was typed, or "" when it does not read as a site (it may be a file path). */
export function siteAddress(input: string): string {
  const typed = input.trim();
  if (!typed || /\s/.test(typed)) return "";
  let text = typed;
  if (!/^[a-z][a-z0-9+.-]*:\/\//i.test(text)) {
    const host = /^(\[::1\]|[\w.-]+)(:\d{1,5})?(?=[/?#]|$)/.exec(text);
    if (!host) return "";
    const local = LOCAL_HOST.test(host[1]);
    const ending = host[1].split(".").at(-1)?.toLowerCase() ?? "";
    if (!local && !host[2] && !(host[1].includes(".") && SITE_ENDINGS.has(ending))) return "";
    text = `${local ? "http" : "https"}://${text}`;
  }
  try {
    const url = new URL(text);
    // An address with a name and password in it would be saved with the layout, so it is not accepted.
    return (url.protocol === "http:" || url.protocol === "https:") && url.hostname && !url.username && !url.password ? url.href : "";
  } catch { return ""; }
}

/** Whether a page would share an origin with this app or its server; such a page could act as the app, so it is not embedded. */
export function isOwnOrigin(address: string, own: readonly string[]): boolean {
  const key = (value: string) => {
    try { const url = new URL(value); return `${LOCAL_HOST.test(url.hostname) ? "loopback" : url.hostname}:${url.port || (url.protocol === "https:" ? "443" : "80")}`; }
    catch { return ""; }
  };
  const target = key(address);
  return own.some((value) => !!value && key(value) === target);
}

export const siteHost = (address: string) => { try { return new URL(address).host; } catch { return address; } };
