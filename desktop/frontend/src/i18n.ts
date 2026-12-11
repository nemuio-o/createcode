import { useSyncExternalStore } from "react";

export type Language = "en" | "ja";
const languageKey = "createcode.language.v1";
const listeners = new Set<() => void>();
function loadLanguage(): Language {
  try { return localStorage.getItem(languageKey) === "ja" ? "ja" : "en"; }
  catch { return "en"; }
}
let currentLanguage: Language = loadLanguage();
function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => listeners.delete(listener);
}
function notify() { listeners.forEach((listener) => listener()); }
export function setLanguage(language: Language): boolean {
  currentLanguage = language;
  let saved = true;
  try { localStorage.setItem(languageKey, language); } catch { saved = false; }
  if (typeof document !== "undefined") document.documentElement.lang = language;
  notify();
  return saved;
}
if (typeof document !== "undefined") document.documentElement.lang = currentLanguage;
if (typeof window !== "undefined") window.addEventListener("storage", (event) => {
  if (event.key !== languageKey) return;
  currentLanguage = event.newValue === "ja" ? "ja" : "en";
  document.documentElement.lang = currentLanguage;
  notify();
});
export function useI18n() {
  const language = useSyncExternalStore(subscribe, () => currentLanguage, () => "en" as Language);
  return { language, setLanguage, t: (english: string, japanese: string) => language === "ja" ? japanese : english };
}
