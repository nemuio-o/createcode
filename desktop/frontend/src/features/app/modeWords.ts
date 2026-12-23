type Translate = (english: string, japanese: string) => string;

const MODES: Record<string, [string, string]> = {
  ask: ["Ask", "質問"],
  plan: ["Plan", "計画"],
  build: ["Build", "実装"],
  architect: ["Architect", "設計"],
};

/** The name of a mode as the mode menu shows it. */
export function modeLabel(mode: string, t: Translate): string {
  const words = MODES[mode];
  return words ? t(words[0], words[1]) : mode;
}
