/** Which "@path" mentions in a message can be attached on send.
 *
 *  Only files the composer actually listed are returned, so a mistyped path
 *  stays plain text instead of failing the send. Images, PDFs, Office files
 *  and videos are excluded: they need their own attachment handling, so their
 *  mentions stay as paths too. */
import { fileMentionsInPrompt } from "./fileMentions";

const specialAttachment = /\.(?:png|jpe?g|webp|gif|pdf|docx?|xlsx?|pptx?|mp4|webm)$/i;

/** Up to `limit` attachable paths, in mention order, without repeats. */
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
