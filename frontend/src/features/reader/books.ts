/* Which library files the reader opens: hosted PDFs of «Файлдар кітапханасы» (lib/data/files-swr). A book's id is
   the Telegram message id that prefixes its served name ("374" for /files/swr/374_IELTS-Trainer.pdf), unique per
   file and stable when the catalogue is regenerated. */
import { FILES, fileUrl, type FileEntry, type FileItem } from '@/lib/data/files-swr';

export interface Book { id: string; name: string; url: string; size?: string; post: FileItem }

/** the book id of a hosted PDF, or null when the reader cannot open it (not hosted, not a PDF) */
export function bookIdOf(e: FileEntry): string | null {
  if (!e.path || !/\.pdf$/i.test(e.path)) return null;
  const m = /^(\d{1,12})_/.exec(e.path);
  return m ? m[1] : null;
}

let index: Map<string, Book> | null = null;
export function bookById(id: string): Book | undefined {
  if (!index) {
    index = new Map();
    for (const post of FILES) for (const e of post.files) {
      const bid = bookIdOf(e);
      if (bid && !index.has(bid)) index.set(bid, { id: bid, name: e.name, url: fileUrl(e)!, size: e.size, post });
    }
  }
  return index.get(id);
}

/** where text mode's blocks of a book are served (tools/reflow-books.py output) */
export const textUrl = (id: string) => `/files/swr-text/${id}.json`;
export const figureUrl = (src: string) => `/files/swr-text/${src.split('/').map(encodeURIComponent).join('/')}`;
