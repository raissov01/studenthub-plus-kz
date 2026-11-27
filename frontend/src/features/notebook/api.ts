/* «Кітаптан сұра» API client (backend/internal/notebook). Asking about a book that is not indexed yet answers 202 with
   its state: the caller polls `bookState` and asks again. */
import { api, apiBlob, apiUpload, ApiError } from '@/lib/account';
import type { Lang } from '@/lib/types';
import { cleanSegments, type Answer, type BookRef, type BookState, type Study, type StudyKind } from './logic';

export type AskResult = { kind: 'answer'; answer: Answer } | { kind: 'indexing'; state: BookState };

/** the language of the answer: the UI language (en too), unlike `lang` of api() which only picks kk / ru messages */
export async function ask(book: BookRef, question: string, lang: Lang): Promise<AskResult> {
  const r = await api<Answer & Partial<BookState>>('/api/notebook/ask', { method: 'POST', body: { book, question, lang }, lang });
  if (typeof r.status === 'string' && !('segments' in r)) return { kind: 'indexing', state: r as unknown as BookState };
  return { kind: 'answer', answer: { found: !!r.found, text: String(r.text ?? ''), segments: cleanSegments(r.segments), citations: Array.isArray(r.citations) ? r.citations : [] } };
}

export type StudyResult = { kind: 'study'; study: Study } | { kind: 'indexing'; state: BookState };

export async function study(book: BookRef, kind: StudyKind, from: number, to: number, lang: Lang): Promise<StudyResult> {
  const r = await api<Study & Partial<BookState>>('/api/notebook/study', { method: 'POST', body: { book, kind, from, to, lang }, lang });
  if (typeof (r as Partial<BookState>).status === 'string' && !('kind' in r && 'found' in r)) return { kind: 'indexing', state: r as unknown as BookState };
  return { kind: 'study', study: r };
}

export const bookState = (book: BookRef, lang: Lang) => api<BookState>(`/api/notebook/books/${book}`, { lang, cache: 'no-store' });

export interface Uploads { items: BookState[]; max: number; maxMB: number; maxPages: number }
export const uploads = (lang: Lang) => api<Uploads>('/api/notebook/uploads', { lang, cache: 'no-store' });

export function uploadBook(file: File, lang: Lang): Promise<BookState> {
  const form = new FormData();
  form.append('file', file, file.name);
  return apiUpload<BookState>('/api/notebook/uploads', form, lang);
}

export const deleteUpload = (ref: BookRef, lang: Lang) => api(`/api/notebook/uploads/${ref.slice(1)}`, { method: 'DELETE', lang });

/** an own upload opened at a page: the file is fetched with the session (it is private) and shown by the browser's
    PDF viewer in a new tab at «#page=N». The tab is opened first (inside the click) so no popup blocker stops it. */
export async function openUpload(ref: BookRef, page: number, lang: Lang): Promise<void> {
  const tab = window.open('', '_blank');
  try {
    const blob = await apiBlob(`/api/notebook/uploads/${ref.slice(1)}/file`, lang);
    const url = URL.createObjectURL(blob);
    if (tab) tab.location.href = url + (blob.type === 'application/pdf' ? `#page=${page}` : '');
    else window.location.href = url;
    setTimeout(() => URL.revokeObjectURL(url), 10 * 60_000);
  } catch (e) {
    tab?.close();
    throw e;
  }
}

export { ApiError };
