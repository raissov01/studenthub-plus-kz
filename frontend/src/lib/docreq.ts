/* «Құжаттарым»: справка requests with status (FEATURE_DOCREQ, backend internal/docreq, docs/DOCREQ.md).
   The student asks their university for a document; its staff move it requested → in progress → ready (where and
   when to pick it up) → collected, or reject it with a reason. Pure helpers tested in lib/docreq.test.ts. */
import { api } from '@/lib/account';
import type { Lang, Pair } from '@/lib/types';

export type DocStatus = 'requested' | 'in_progress' | 'ready' | 'collected' | 'rejected' | 'cancelled';
export interface DocType { code: string; titleKk: string; titleRu: string; active: boolean }
export interface DocEvent { status: DocStatus; note: string | null; at: string }
export interface DocRequest {
  id: number; university: string; type: string; titleKk: string; titleRu: string; purpose: string; copies: number;
  status: DocStatus; pickup: string | null; reason: string | null; createdAt: string; updatedAt: string; history?: DocEvent[];
  /** console only */
  name?: string | null; faculty?: string | null; course?: number | null;
}
export type Blocked = 'not_student' | 'no_university' | 'not_verified';
export interface MineResp { items: DocRequest[]; types: DocType[]; university: string; blocked: Blocked | null; perDay: number }

export const getMine = (lang: Lang) => api<MineResp>('/api/me/doc-requests', { lang, cache: 'no-store' });
export const createDocRequest = (b: { type: string; purpose: string; copies: number }, lang: Lang) =>
  api<{ item: DocRequest }>('/api/me/doc-requests', { method: 'POST', body: b, lang });
export const cancelDocRequest = (id: number, lang: Lang) => api(`/api/me/doc-requests/${id}/cancel`, { method: 'POST', lang });
export const getQueue = (status: 'open' | 'done', lang: Lang) =>
  api<{ items: DocRequest[]; scope: string }>(`/api/console/doc-requests?status=${status}`, { lang, cache: 'no-store' });
export const moveDocRequest = (id: number, b: { status: DocStatus; pickup?: string; reason?: string }, lang: Lang) =>
  api<{ ok: true; status: DocStatus }>(`/api/console/doc-requests/${id}`, { method: 'POST', body: b, lang });
export const getDocTypes = (lang: Lang, university = '') =>
  api<{ university: string; types: DocType[]; custom: boolean }>(`/api/console/doc-types${university ? '?university=' + encodeURIComponent(university) : ''}`, { lang, cache: 'no-store' });
export const putDocTypes = (types: DocType[], lang: Lang, university = '') =>
  api<{ university: string; types: DocType[]; custom: boolean }>('/api/console/doc-types', { method: 'PUT', body: university ? { university, types } : { types }, lang });

export const STATUS_LABEL: Record<DocStatus, Pair> = {
  requested: ['Сұралды', 'Запрошена'],
  in_progress: ['Дайындалуда', 'Готовится'],
  ready: ['Дайын, алуға болады', 'Готова, можно забрать'],
  collected: ['Алынды', 'Получена'],
  rejected: ['Қабылданбады', 'Отклонена'],
  cancelled: ['Тоқтатылды', 'Отменена'],
};
/** badge tone of each status (existing badge classes) */
export const STATUS_TONE: Record<DocStatus, string> = {
  requested: 'b-line', in_progress: 'b-sky', ready: 'b-ok', collected: 'b-line', rejected: 'b-bad', cancelled: 'b-line',
};

/** the moves the staff may make next (the server's status machine) */
export const NEXT: Record<DocStatus, DocStatus[]> = {
  requested: ['in_progress', 'rejected'], in_progress: ['ready', 'rejected'], ready: ['collected'], collected: [], rejected: [], cancelled: [],
};
export const canMove = (from: DocStatus, to: DocStatus) => NEXT[from].includes(to);

/** the steps of the happy path and how far the request got (0..3); -1 when it ended without the document */
export const STEPS: DocStatus[] = ['requested', 'in_progress', 'ready', 'collected'];
export const stepOf = (s: DocStatus) => (s === 'rejected' || s === 'cancelled' ? -1 : STEPS.indexOf(s));

/** still waiting on the university (or on the student, when ready) */
export const isOpen = (s: DocStatus) => s === 'requested' || s === 'in_progress' || s === 'ready';

/** the document's title in the interface language (English reads the Russian one) */
export const docTitle = (r: Pick<DocRequest, 'titleKk' | 'titleRu'> | DocType, lang: Lang) => (lang === 'kk' ? r.titleKk : r.titleRu);

/** a valid list for PUT /api/console/doc-types: code (latin, 2–32), both titles (≤120), no repeats, at most 20 */
export function validTypes(list: DocType[]): boolean {
  if (list.length > 20) return false;
  const seen = new Set<string>();
  for (const t of list) {
    const kk = t.titleKk.trim(), ru = t.titleRu.trim();
    if (!/^[a-z0-9_]{2,32}$/.test(t.code) || seen.has(t.code) || !kk || !ru || kk.length > 120 || ru.length > 120) return false;
    seen.add(t.code);
  }
  return true;
}

/** a code from a Russian / Kazakh title for a new list row («Справка для общежития» → dorm-like latin slug or doc_N) */
export function codeFor(title: string, taken: string[]): string {
  const base = title.toLowerCase().replace(/[^a-z0-9]+/g, '_').replace(/^_+|_+$/g, '').slice(0, 24);
  let code = base.length >= 2 ? base : 'doc';
  let n = 1;
  while (taken.includes(code)) code = `${base.length >= 2 ? base : 'doc'}_${++n}`;
  return code;
}
