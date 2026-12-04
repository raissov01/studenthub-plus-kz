/* The licensed library under /files/* (books /files/swr/, text mode /files/swr-text/) is for signed-in accounts only:
   the edge Caddy asks GET /api/auth/files (forward_auth) before it serves a file, and answers 401 without a session
   (docs/READER.md «Файлдарға кіру»). A cookie session goes with every same-origin request by itself (a plain link,
   pdf.js, <img>). The Telegram Mini App's session is a Bearer token kept in memory (lib/account.ts), which the browser
   never adds on its own, so: pdf.js and the text JSON send it as a header (fileHeaders) and a figure is fetched into a
   blob URL. A download stays a plain browser download (streamed, nothing held in memory) whenever the cookie works,
   after a cheap check that the session is still alive; a Mini App sign-in sets the cookie too (backend startSession),
   so the Bearer token is the fallback only when the WebView does not keep it. Then the file goes through fetch + blob,
   held in memory, so only up to BLOB_MAX: a book is up to ~470 MB, which a phone WebView does not survive. */
import { authHeaders } from '@/lib/account';

/** the session check the edge Caddy asks too (backend/internal/auth/files.go) */
export const FILES_CHECK = '/api/auth/files';

/** headers for a read of a library file: the Mini App's Bearer token, none with a cookie session */
export const fileHeaders = (): Record<string, string> => authHeaders();
/** the session is a Bearer token: the browser will not send it with a plain link or <img> */
export const bearerSession = () => !!fileHeaders().authorization;

/** what an answer from /files (or the check) means for the student */
export type FileAccess = 'ok' | 'signin' | 'restricted' | 'error';
export function accessOf(status: number): FileAccess {
  if (status >= 200 && status < 300) return 'ok';
  if (status === 401) return 'signin';
  if (status === 403) return 'restricted';
  return 'error';
}

/** pdf.js reports an HTTP failure as UnexpectedResponseException with the status (MissingPDFException for 404) */
export function pdfAccess(e: unknown): FileAccess {
  const status = (e as { status?: unknown })?.status;
  return typeof status === 'number' ? accessOf(status) : 'error';
}

/** the served file name of a /files/... URL ("/files/swr/147_Writing%20IELTS.pdf" → "147_Writing IELTS.pdf") */
export function fileNameOf(url: string): string {
  const last = url.split(/[?#]/)[0].split('/').pop() || 'file';
  try { return decodeURIComponent(last); } catch { return last; }
}

/** Ask the session check before opening a file: 'signin' (401) / 'restricted' (403), otherwise 'ok'. Anything else (no
    answer, an older API without the check) is 'ok' too: the check is only for a friendly answer, the server decides.
    The reader asks it before pdf.js opens the book, so pdf.js never meets a refused first request (its worker then
    leaves an unhandled rejection behind). */
export async function checkFiles(f: typeof fetch = (...a) => fetch(...a), headers: Record<string, string> = fileHeaders()): Promise<'ok' | 'signin' | 'restricted'> {
  try {
    const a = accessOf((await f(FILES_CHECK, { credentials: 'same-origin', cache: 'no-store', headers })).status);
    return a === 'signin' || a === 'restricted' ? a : 'ok';
  } catch {
    return 'ok';
  }
}

/** the largest file a Bearer-only session downloads through memory (fetch + blob); a larger one gets 'too-big' */
export const BLOB_MAX = 50 * 1024 * 1024;

/** what a download came to: FileAccess, or 'too-big' (Bearer-only session, the file is over BLOB_MAX) */
export type DownloadResult = FileAccess | 'too-big';

export interface DownloadDeps {
  fetch: typeof fetch;
  headers: Record<string, string>;
  /** start the browser's download of href (a same-origin URL or a blob URL) */
  save: (href: string, name: string) => void;
  blobUrl: (b: Blob) => string;
}

function browserDeps(): DownloadDeps {
  return {
    fetch: (...a) => fetch(...a),
    headers: fileHeaders(),
    save: (href, name) => {
      const a = document.createElement('a');
      a.href = href; a.download = name;
      document.body.appendChild(a); a.click(); a.remove();
      if (href.startsWith('blob:')) setTimeout(() => URL.revokeObjectURL(href), 30_000);
    },
    blobUrl: b => URL.createObjectURL(b),
  };
}

/** Read a response body into a Blob, at most max bytes: null (and the read cancelled) when the file is larger, by its
    Content-Length or, without one (a compressed or chunked answer), by the bytes read so far. */
export async function readCapped(r: Response, max: number): Promise<Blob | null> {
  const len = Number(r.headers.get('content-length'));
  if (len > max) { void r.body?.cancel().catch(() => {}); return null; }
  if (!r.body) return r.blob();
  const reader = r.body.getReader();
  const parts: Uint8Array[] = [];
  let n = 0;
  for (;;) {
    const { done, value } = await reader.read();
    if (done) break;
    n += value.byteLength;
    if (n > max) { void reader.cancel().catch(() => {}); return null; }
    parts.push(value);
  }
  return new Blob(parts as BlobPart[], { type: r.headers.get('content-type') || '' });
}

/** Download a library file for a signed-in student. 'signin' = the session ran out (show the sign-in prompt),
    'restricted' = the account is restricted, 'error' = the file could not be fetched, 'too-big' = only the Bearer token
    works here and the file is over BLOB_MAX (offer the Telegram post instead). The check is only for a friendly
    answer: a check that fails otherwise (no network, an older API) still starts the download, and the server decides.
    With a Bearer session the check goes first WITHOUT the header: a 204 means the cookie works (a Mini App sign-in
    sets it too) and the browser downloads the file itself. Telegram.WebApp.downloadFile is not used: the Telegram
    client fetches the URL on its own, without the WebView's cookie or our header, and /files would answer 401. */
export async function downloadFile(url: string, deps: DownloadDeps = browserDeps()): Promise<DownloadResult> {
  const name = fileNameOf(url);
  try {
    if (!deps.headers.authorization) {
      const a = await checkFiles(deps.fetch, {});
      if (a !== 'ok') return a;
      deps.save(url, name);
      return 'ok';
    }
    // a Bearer session: does the cookie work in this WebView too? Only a clear 2xx says so.
    const viaCookie = await deps.fetch(FILES_CHECK, { credentials: 'same-origin', cache: 'no-store', headers: {} }).then(r => accessOf(r.status), () => 'error' as const);
    if (viaCookie === 'ok') { deps.save(url, name); return 'ok'; }
    if (viaCookie === 'restricted') return viaCookie;
    // no cookie here (401, or no clear answer): the file comes through memory with the Bearer token, up to BLOB_MAX
    const r = await deps.fetch(url, { headers: deps.headers, credentials: 'same-origin' });
    const a = accessOf(r.status);
    if (a !== 'ok') return a;
    const b = await readCapped(r, BLOB_MAX);
    if (!b) return 'too-big';
    deps.save(deps.blobUrl(b), name);
    return 'ok';
  } catch {
    return 'error';
  }
}
