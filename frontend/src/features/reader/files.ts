/* The licensed library under /files/* (books /files/swr/, text mode /files/swr-text/) is for signed-in accounts only:
   the edge Caddy asks GET /api/auth/files (forward_auth) before it serves a file, and answers 401 without a session
   (docs/READER.md «Файлдарға кіру»). A cookie session goes with every same-origin request by itself (a plain link,
   pdf.js, <img>). The Telegram Mini App's session is a Bearer token kept in memory (lib/account.ts), which the browser
   never adds on its own, so: pdf.js and the text JSON send it as a header (fileHeaders), a figure is fetched into a
   blob URL, and a download goes through fetch + blob. With a cookie session a download stays a plain browser download
   (streamed, nothing held in memory) after a cheap check that the session is still alive. */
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

/** Download a library file for a signed-in student. 'signin' = the session ran out (show the sign-in prompt),
    'restricted' = the account is restricted, 'error' = the file could not be fetched. The cookie path's check is only
    for a friendly answer: a check that fails otherwise (no network, an older API) still starts the download, and the
    server decides. */
export async function downloadFile(url: string, deps: DownloadDeps = browserDeps()): Promise<FileAccess> {
  const name = fileNameOf(url);
  try {
    if (deps.headers.authorization) {
      const r = await deps.fetch(url, { headers: deps.headers, credentials: 'same-origin' });
      const a = accessOf(r.status);
      if (a !== 'ok') return a;
      deps.save(deps.blobUrl(await r.blob()), name);
      return 'ok';
    }
    const a = await checkFiles(deps.fetch, deps.headers);
    if (a !== 'ok') return a;
    deps.save(url, name);
    return 'ok';
  } catch {
    return 'error';
  }
}
