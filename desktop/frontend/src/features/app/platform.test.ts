import assert from "node:assert/strict";
import test from "node:test";
import {
  applyPlatformAttributes,
  chromeFor,
  createCommandGate,
  detectPlatform,
  inputPlatformFor,
  isModKey,
  isNativeWindowLocation,
  resolvePlatformInfo,
  shortcutLabel,
} from "./platform.ts";

test("detectPlatform reads the WebView user agents of each desktop OS", () => {
  assert.equal(detectPlatform({ userAgent: "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Edg/131.0", platform: "Win32" }), "windows");
  assert.equal(detectPlatform({ userAgent: "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15", platform: "MacIntel", maxTouchPoints: 0 }), "mac");
  assert.equal(detectPlatform({ userAgent: "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/605.1.15", platform: "Linux x86_64" }), "linux");
  assert.equal(detectPlatform({ userAgentData: { platform: "macOS" } }), "mac");
  assert.equal(detectPlatform({ userAgent: "Mozilla/5.0 (Linux; Android 15; Pixel 9)", platform: "Linux armv8l" }), "android");
  assert.equal(detectPlatform({ userAgent: "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X)", platform: "iPhone" }), "ios");
  assert.equal(detectPlatform({ userAgent: "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)", platform: "MacIntel", maxTouchPoints: 5 }), "ios", "iPadOS poses as a Mac");
  assert.equal(detectPlatform(undefined), "other");
});

test("chromeFor uses the native shell only inside the Wails window", () => {
  assert.equal(chromeFor("windows", true), "windows");
  assert.equal(chromeFor("mac", true), "mac");
  assert.equal(chromeFor("linux", true), "linux");
  assert.equal(chromeFor("mac", false), "web");
  assert.equal(chromeFor("windows", false, "mac"), "mac", "browser verification can preview a shell");
  assert.equal(chromeFor("windows", false, "bogus"), "web");
  assert.equal(chromeFor("mac", true, "windows"), "mac", "the preview switch never changes the real window");
  assert.equal(inputPlatformFor("windows", "mac"), "mac");
  assert.equal(inputPlatformFor("linux", "web"), "linux");
});

test("isModKey: Cmd on Apple platforms, Ctrl elsewhere", () => {
  assert.equal(isModKey({ ctrlKey: false, metaKey: true }, "mac"), true);
  assert.equal(isModKey({ ctrlKey: true, metaKey: false }, "mac"), false, "Ctrl+K stays an Emacs key in Mac text fields");
  assert.equal(isModKey({ ctrlKey: true, metaKey: false }, "windows"), true);
  assert.equal(isModKey({ ctrlKey: false, metaKey: true }, "linux"), false, "Super is the desktop's key, not ours");
  assert.equal(isModKey({ ctrlKey: true, metaKey: true }, "windows"), false);
});

test("shortcutLabel follows each platform's notation", () => {
  assert.equal(shortcutLabel("Mod+F", "windows"), "Ctrl+F");
  assert.equal(shortcutLabel("Mod+F", "linux"), "Ctrl+F");
  assert.equal(shortcutLabel("Mod+F", "mac"), "⌘F");
  assert.equal(shortcutLabel("Mod+,", "mac"), "⌘,");
  assert.equal(shortcutLabel("Mod+Shift+F", "mac"), "⇧⌘F");
  assert.equal(shortcutLabel("Mod+Shift+F", "windows"), "Ctrl+Shift+F");
});

test("isNativeWindowLocation accepts the Wails origins of all three desktop OSes", () => {
  assert.equal(isNativeWindowLocation({ protocol: "http:", hostname: "wails.localhost" }), true, "Windows (WebView2)");
  assert.equal(isNativeWindowLocation({ protocol: "wails:", hostname: "localhost" }), true, "macOS and Linux");
  assert.equal(isNativeWindowLocation({ protocol: "http:", hostname: "localhost" }), false, "browser on loopback");
  assert.equal(isNativeWindowLocation({ protocol: "https:", hostname: "createcode.example.ts.net" }), false, "tailnet browser");
  assert.equal(isNativeWindowLocation(undefined), false);
});

test("resolvePlatformInfo gives the mac shell to the macOS window served from wails://localhost", () => {
  const mac = resolvePlatformInfo({ location: { protocol: "wails:", hostname: "localhost", search: "" }, navigator: { platform: "MacIntel", userAgent: "Macintosh" } });
  assert.deepEqual(mac, { platform: "mac", chrome: "mac", input: "mac" });
  const linux = resolvePlatformInfo({ location: { protocol: "wails:", hostname: "localhost", search: "" }, navigator: { platform: "Linux x86_64" } });
  assert.equal(linux.chrome, "linux");
  const browser = resolvePlatformInfo({ location: { protocol: "http:", hostname: "localhost", search: "" }, navigator: { platform: "MacIntel", userAgent: "Macintosh" } });
  assert.equal(browser.chrome, "web");
});

test("resolvePlatformInfo and applyPlatformAttributes", () => {
  const native = resolvePlatformInfo({ location: { hostname: "wails.localhost", search: "?chrome=linux" }, navigator: { platform: "MacIntel", userAgent: "Macintosh" } });
  assert.deepEqual(native, { platform: "mac", chrome: "mac", input: "mac" });
  const preview = resolvePlatformInfo({ location: { hostname: "127.0.0.1", search: "?chrome=windows" }, navigator: { platform: "Linux x86_64" } });
  assert.deepEqual(preview, { platform: "linux", chrome: "windows", input: "windows" });
  const root = { dataset: {} as Record<string, string> } as unknown as HTMLElement;
  applyPlatformAttributes(root, preview);
  assert.equal(root.dataset.platform, "windows");
  assert.equal(root.dataset.chrome, "windows");
});

test("createCommandGate runs a command once when the menu and the key both deliver it", () => {
  let now = 1000;
  const gate = createCommandGate(300, () => now);
  assert.equal(gate("find"), true);
  now += 20;
  assert.equal(gate("find"), false, "second delivery of the same keystroke");
  assert.equal(gate("settings"), true, "other commands are independent");
  now += 400;
  assert.equal(gate("find"), true, "a later press runs again");
});
