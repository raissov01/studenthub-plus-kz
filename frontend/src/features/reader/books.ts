/* Which library files the reader opens: hosted PDFs of «Файлдар кітапханасы» (lib/data/files-swr). A book's id is
   the Telegram message id that prefixes its served name ("374" for /files/swr/374_IELTS-Trainer.pdf), unique per
   file and stable when the catalogue is regenerated. */
import { FILES, type FileEntry, type FileItem } from '@/lib/data/files-swr';

export interface Book { id: string; name: string; url: string; size?: string; post: FileItem }

/** the book id of a hosted PDF, or null when the reader cannot open it (not hosted, not a PDF) */
export function bookIdOf(e: FileEntry): string | null {
  // one plain file name under /files/swr/: nothing that could point elsewhere (no slash, no dot-dot, no scheme), also
  // once decoded (the catalogue stores names percent-encoded: "147_Writing%20IELTS.pdf")
  if (!e.path || !/\.pdf$/i.test(e.path) || /[?#\s]/.test(e.path)) return null;
  let name: string;
  try { name = decodeURIComponent(e.path); } catch { return null; }
  if (/[\/\\]|\.\.|^[a-z]+:/i.test(name) || /[\/\\]/.test(e.path)) return null;
  const m = /^(\d{1,12})_/.exec(e.path);
  return m ? m[1] : null;
}

let index: Map<string, Book> | null = null;
export function bookById(id: string): Book | undefined {
  if (!index) {
    index = new Map();
    for (const post of FILES) for (const e of post.files) {
      const bid = bookIdOf(e);
      if (bid && !index.has(bid)) index.set(bid, { id: bid, name: e.name, url: bookUrl(e.path!), size: e.size, post });
    }
  }
  return index.get(id);
}

/** the only place the reader loads a PDF from: our own /files/swr/ (same origin; never a URL from the address bar).
    The catalogue path is already URL-encoded and checked by bookIdOf, the same link «Жүктеу» uses. */
export const bookUrl = (path: string) => `/files/swr/${path}`;

/** where text mode's blocks of a book are served (tools/reflow-books.py output) */
export const textUrl = (id: string) => `/files/swr-text/${id}.json`;
export const figureUrl = (src: string) => `/files/swr-text/${src.split('/').map(encodeURIComponent).join('/')}`;
