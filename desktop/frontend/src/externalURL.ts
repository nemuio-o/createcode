/** Opens an address in the user's own browser: through Wails in the desktop app, else in a new window. */
export function openExternalURL(url: string) {
  const runtime = (window as Window & { wails?: { Browser?: { OpenURL?: (target: string) => unknown } } }).wails;
  if (typeof runtime?.Browser?.OpenURL === "function") {
    void runtime.Browser.OpenURL(url);
    return;
  }
  window.open(url, "_blank", "noopener,noreferrer");
}
