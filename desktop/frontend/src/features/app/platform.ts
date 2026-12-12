export type Platform = "windows" | "mac" | "linux" | "ios" | "android" | "other";
export type Chrome = "windows" | "mac" | "linux" | "web";

type NavigatorLike = {
  platform?: string;
  userAgent?: string;
  userAgentData?: { platform?: string };
  maxTouchPoints?: number;
};

export function detectPlatform(nav: NavigatorLike | undefined): Platform {
  if (!nav) return "other";
  const hint = `${nav.userAgentData?.platform ?? ""} ${nav.platform ?? ""}`.toLowerCase();
  const ua = (nav.userAgent ?? "").toLowerCase();
  if (/android/.test(ua) || /android/.test(hint)) return "android";
  if (/iphone|ipad|ipod/.test(ua) || /iphone|ipad|ipod/.test(hint)) return "ios";

  if ((/mac/.test(hint) || /macintosh|mac os x/.test(ua)) && (nav.maxTouchPoints ?? 0) > 1) return "ios";
  if (/win/.test(hint) || /windows nt/.test(ua)) return "windows";
  if (/mac/.test(hint) || /macintosh|mac os x/.test(ua)) return "mac";
  if (/linux|x11|cros/.test(hint) || /linux|x11/.test(ua)) return "linux";
  return "other";
}

const CHROMES: readonly Chrome[] = ["windows", "mac", "linux", "web"];

export function chromeFor(platform: Platform, native: boolean, override?: string | null): Chrome {
  if (native) {
    if (platform === "windows" || platform === "mac" || platform === "linux") return platform;
    return "windows";
  }
  const preview = (override ?? "").toLowerCase() as Chrome;
  return CHROMES.includes(preview) ? preview : "web";
}

export function inputPlatformFor(platform: Platform, chrome: Chrome): Platform {
  if (chrome === "mac") return "mac";
  if (chrome === "windows") return "windows";
  if (chrome === "linux") return "linux";
  return platform;
}

const usesCommandKey = (platform: Platform) => platform === "mac" || platform === "ios";

export function isModKey(event: { ctrlKey: boolean; metaKey: boolean }, platform: Platform): boolean {
  return usesCommandKey(platform) ? event.metaKey && !event.ctrlKey : event.ctrlKey && !event.metaKey;
}

const MAC_SYMBOLS: Record<string, string> = { Mod: "⌘", Shift: "⇧", Alt: "⌥", Ctrl: "⌃" };

export function shortcutLabel(shortcut: string, platform: Platform): string {
  const parts = shortcut.split("+").map((part) => part.trim()).filter(Boolean);
  const key = parts.pop() ?? "";
  if (usesCommandKey(platform)) {
    const order = ["Ctrl", "Alt", "Shift", "Mod"];
    const mods = order.filter((mod) => parts.includes(mod)).map((mod) => MAC_SYMBOLS[mod]);
    return mods.join("") + key.toUpperCase();
  }
  return [...parts.map((part) => (part === "Mod" ? "Ctrl" : part)), key.toUpperCase()].join("+");
}

export type PlatformInfo = { platform: Platform; chrome: Chrome; input: Platform };

type LocationLike = { protocol?: string; hostname?: string; search?: string };

export function isNativeWindowLocation(location: LocationLike | undefined): boolean {
  return location?.protocol === "wails:" || location?.hostname === "wails.localhost";
}

export function resolvePlatformInfo(win: { location?: LocationLike; navigator?: NavigatorLike } | undefined): PlatformInfo {
  const platform = detectPlatform(win?.navigator);
  const native = isNativeWindowLocation(win?.location);
  let override: string | null = null;
  try {
    override = new URLSearchParams(win?.location?.search ?? "").get("chrome");
  } catch {
    override = null;
  }
  const chrome = chromeFor(platform, native, override);
  return { platform, chrome, input: inputPlatformFor(platform, chrome) };
}

export function applyPlatformAttributes(root: HTMLElement, info: PlatformInfo): void {
  root.dataset.platform = info.input;
  root.dataset.chrome = info.chrome;
}

let current: PlatformInfo | undefined;

export function platformInfo(): PlatformInfo {
  if (!current) current = resolvePlatformInfo(typeof window === "undefined" ? undefined : window);
  return current;
}

export function createCommandGate(windowMs = 300, now: () => number = () => Date.now()): (action: string) => boolean {
  const last = new Map<string, number>();
  return (action) => {
    const at = now();
    const previous = last.get(action);
    last.set(action, at);
    return previous === undefined || at - previous >= windowMs;
  };
}

