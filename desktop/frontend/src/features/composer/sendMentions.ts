import { fileMentionsInPrompt } from "./fileMentions";

const specialAttachment = /\.(?:png|jpe?g|webp|gif|pdf|docx?|xlsx?|pptx?|mp4|webm)$/i;

export function mentionAttachmentPaths(prompt: string, knownFiles: string[], limit = 20): string[] {
  if (!knownFiles.length) return [];
  const known = new Set(knownFiles);
  const out: string[] = [];
  for (const path of fileMentionsInPrompt(prompt)) {
    if (out.length >= limit) break;
    if (!known.has(path)) continue;
    if (specialAttachment.test(path)) continue;
    out.push(path);
  }
  return out;
}

