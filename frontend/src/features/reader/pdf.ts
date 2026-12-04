/* pdf.js for the reader, loaded only on /read/<id>. The worker comes from our own build (webpack emits it under
   /_next/static, so `worker-src 'self'` covers it). Books open by HTTP range requests: disableAutoFetch + disableStream
   + a 256 KB chunk mean only the pages on screen (and the file's cross-reference table) are downloaded, so a 100 MB
   scanned book opens after a few hundred KB. */
import type { PDFDocumentProxy, PDFPageProxy } from 'pdfjs-dist/types/src/display/api';

export type PdfJs = typeof import('pdfjs-dist/legacy/build/pdf.mjs');
export type { PDFDocumentProxy, PDFPageProxy };

let lib: Promise<PdfJs> | null = null;

export function loadPdfJs(): Promise<PdfJs> {
  lib ??= (async () => {
    const pdfjs = await import('pdfjs-dist/legacy/build/pdf.mjs');
    try {
      pdfjs.GlobalWorkerOptions.workerPort = new Worker(new URL('pdfjs-dist/legacy/build/pdf.worker.min.mjs', import.meta.url), { type: 'module' });
    } catch {
      // no module workers (very old browsers): the worker's code runs on the page's thread instead
      const worker = await import('pdfjs-dist/legacy/build/pdf.worker.mjs');
      (globalThis as unknown as { pdfjsWorker: unknown }).pdfjsWorker = worker;
    }
    return pdfjs;
  })();
  return lib;
}

export const RANGE_CHUNK = 256 * 1024;

/** `headers`: the Mini App's Bearer token for /files (files.ts fileHeaders); a cookie session goes by itself (same
    origin). A refused file (401 / 403) rejects with pdf.js's UnexpectedResponseException carrying `status`. */
export async function openPdf(url: string, headers: Record<string, string> = {}, onProgress?: (loaded: number, total: number) => void): Promise<PDFDocumentProxy> {
  const pdfjs = await loadPdfJs();
  const task = pdfjs.getDocument({
    url, httpHeaders: headers, disableAutoFetch: true, disableStream: true, rangeChunkSize: RANGE_CHUNK, isEvalSupported: false,
    withCredentials: false, enableXfa: false,
  });
  if (onProgress) task.onProgress = (p: { loaded: number; total: number }) => onProgress(p.loaded, p.total);
  // a failed open (a refused or missing file) is torn down at once, so the worker's stream does not reject on its own
  return task.promise.catch(async (e: unknown) => { await task.destroy().catch(() => {}); throw e; });
}

/** One text item of a page in page-relative coordinates (top-left origin, 0..1), horizontal text only. */
export interface TextItem { str: string; x: number; y: number; w: number; h: number }

/** the page's text items, normalized (pdf.js text content at scale 1) */
export async function pageItems(page: PDFPageProxy): Promise<TextItem[]> {
  const pdfjs = await loadPdfJs();
  const vp = page.getViewport({ scale: 1 });
  const tc = await page.getTextContent();
  const out: TextItem[] = [];
  for (const it of tc.items) {
    if (!('str' in it) || !it.str) continue;
    const t = pdfjs.Util.transform(vp.transform, it.transform);
    const h = Math.hypot(t[2], t[3]);
    out.push({ str: it.str, x: t[4] / vp.width, y: (t[5] - h) / vp.height, w: (it.width * vp.scale) / vp.width, h: h / vp.height });
  }
  return out;
}

/** whether a page has a text layer worth selecting (a scanned page without OCR has none) */
export const hasText = (items: TextItem[]) => items.reduce((n, i) => n + i.str.trim().length, 0) >= 20;
