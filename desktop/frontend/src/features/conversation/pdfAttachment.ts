import * as pdfjs from "pdfjs-dist";
import workerURL from "pdfjs-dist/build/pdf.worker.min.mjs?url";

pdfjs.GlobalWorkerOptions.workerSrc = workerURL;

export const MAX_PDF_BYTES = 10 * 1024 * 1024;
export const MAX_PDF_PAGES = 100;
export const MAX_PDF_TEXT_CHARS = 250_000;

export type PDFAttachmentPreview = {
  byteLength: number;
  pageCount: number;
  previewDataUrl: string;
  text: string;
  textTruncated: boolean;
};

/** Extracts a bounded text layer and renders the first page for composer preview. */
export async function previewPDF(data: Uint8Array): Promise<PDFAttachmentPreview> {
  if (data.byteLength === 0) throw new Error("The selected PDF is empty.");
  if (data.byteLength > MAX_PDF_BYTES) throw new Error("PDF files are limited to 10 MiB each.");

  const task = pdfjs.getDocument({ data, maxImageSize: 4_000_000, enableXfa: false, stopAtErrors: true });
  try {
    const document = await task.promise;
    if (document.numPages > MAX_PDF_PAGES) {
      throw new Error(`PDF files are limited to ${MAX_PDF_PAGES} pages.`);
    }

    const chunks: string[] = [];
    let charCount = 0;
    let textTruncated = false;
    for (let pageNumber = 1; pageNumber <= document.numPages; pageNumber++) {
      const page = await document.getPage(pageNumber);
      const content = await page.getTextContent();
      let pageText = "";
      for (const item of content.items) {
        if (!("str" in item)) continue;
        const next = `${item.str}${item.hasEOL ? "\n" : " "}`;
        const remaining = MAX_PDF_TEXT_CHARS - charCount;
        if (remaining <= 0) {
          textTruncated = true;
          break;
        }
        pageText += next.slice(0, remaining);
        charCount += Math.min(next.length, remaining);
        if (next.length > remaining) {
          textTruncated = true;
          break;
        }
      }
      if (pageText.trim()) chunks.push(`--- Page ${pageNumber} ---\n${pageText.trim()}`);
      if (textTruncated) break;
    }
    const page = await document.getPage(1);
    const original = page.getViewport({ scale: 1 });
    const scale = Math.min(1, 1200 / original.width, 1600 / original.height);
    const viewport = page.getViewport({ scale: Math.max(scale, 0.1) });
    const canvas = window.document.createElement("canvas");
    canvas.width = Math.max(1, Math.floor(viewport.width));
    canvas.height = Math.max(1, Math.floor(viewport.height));
    const renderTask = page.render({ canvas, viewport, background: "#ffffff" });
    await renderTask.promise;
    const previewDataUrl = canvas.toDataURL("image/png");
    canvas.width = 0;
    canvas.height = 0;
    return { byteLength: data.byteLength, pageCount: document.numPages, previewDataUrl, text: chunks.join("\n\n"), textTruncated };
  } finally {
    await task.destroy();
  }
}
