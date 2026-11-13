/* Saved searches with new-match alerts (FEATURE_ALERTS, backend internal/alerts, docs/ALERTS.md).
   A student saves the search they are looking at (query + filters); the server sends at most one digest a day with
   the items that appeared since, each item once, linking to /alerts?id=<search>. The match rules below are the
   server's (backend/internal/alerts/match.go) so the results page shows what the alert counted. Pure; tested in
   lib/alerts.test.ts. */
import { api } from '@/lib/account';
import type { Job, Lang, Opportunity } from '@/lib/types';
import type { UiState } from '@/lib/defaults';

export const MAX_SAVED = 10;
export type SavedScope = 'all' | 'jobs' | 'opps';
export interface SavedFilters {
  category?: string;
  city?: string;
  pay?: 'paid' | 'unpaid';
  noExp?: boolean;
  deadlineDays?: number;
  tags?: string[];
}
export interface SavedSearch {
  id: number;
  name: string;
  query: string;
  scope: SavedScope;
  filters: SavedFilters;
  alerts: boolean;
  lastAlertAt: string | null;
  createdAt: string;
}
export type NewSearch = Pick<SavedSearch, 'name' | 'query' | 'scope' | 'filters'>;

export const listSaved = (lang: Lang) => api<{ items: SavedSearch[]; max: number }>('/api/me/saved-searches', { lang, cache: 'no-store' });
export const createSaved = (s: NewSearch, lang: Lang) => api<{ item: SavedSearch }>('/api/me/saved-searches', { method: 'POST', body: s, lang });
export const patchSaved = (id: number, p: { alerts?: boolean; name?: string }, lang: Lang) =>
  api<{ item: SavedSearch }>(`/api/me/saved-searches/${id}`, { method: 'PATCH', body: p, lang });
export const deleteSaved = (id: number, lang: Lang) => api(`/api/me/saved-searches/${id}`, { method: 'DELETE', lang });

/** job filter flags of the UI that a saved search keeps as tags («Бүгінгі» is a moment, not a search) */
const SAVED_TAGS = ['daily', 'remote', 'near', 'evening'] as const;

/** the search being looked at, as a saved search: «Іздеу» (scope from the sheet), the jobs or the internships section */
export function searchFromUi(cat: 'all' | 'jobs' | 'intern', ui: Pick<UiState, 'sq' | 'sk' | 'jf' | 'city'>): NewSearch {
  const query = ui.sq.trim().replace(/\s+/g, ' ').slice(0, 100);
  const filters: SavedFilters = {};
  let scope: SavedScope = 'all';
  if (cat === 'jobs') {
    scope = 'jobs';
    if (ui.city && ui.city !== 'all') filters.city = ui.city;
    if (ui.jf.noexp) filters.noExp = true;
    const tags = SAVED_TAGS.filter(k => ui.jf[k]);
    if (tags.length) filters.tags = [...tags];
  } else if (cat === 'intern') {
    scope = 'opps';
  } else if (ui.sk === 'jobs') scope = 'jobs';
  else if (ui.sk === 'intern') scope = 'opps';
  return { name: query, query, scope, filters };
}

/** «every word of the query is in title, organisation or description», both languages, case-insensitive */
function queryMatches(q: string, parts: (string | undefined)[]): boolean {
  const words = q.trim().toLowerCase().split(/\s+/).filter(Boolean);
  if (!words.length) return true;
  const hay = parts.filter(Boolean).join(' ').toLowerCase();
  return words.every(w => hay.includes(w));
}

/** days from today (YYYY-MM-DD) to a deadline; null without one */
function daysUntil(deadline: string | null | undefined, today: string): number | null {
  if (!deadline || !/^\d{4}-\d{2}-\d{2}$/.test(deadline)) return null;
  return Math.round((Date.parse(deadline + 'T00:00:00Z') - Date.parse(today + 'T00:00:00Z')) / 86_400_000);
}

export type Matchable = { kind: 'jobs'; item: Job } | { kind: 'opportunities'; item: Opportunity };

/** the server's Matches(): does the item satisfy the saved search on `today` (YYYY-MM-DD, Almaty) */
export function matchesSaved(s: Pick<SavedSearch, 'query' | 'scope' | 'filters'>, m: Matchable, today: string): boolean {
  const job = m.kind === 'jobs';
  if (s.scope === 'jobs' && !job) return false;
  if (s.scope === 'opps' && job) return false;
  const f = s.filters || {};
  const it = m.item;
  if (f.category) {
    if (m.kind === 'jobs') { if ((m.item.subtype || 'parttime') !== f.category) return false; }
    else if (m.item.type !== f.category && m.item.subtype !== f.category) return false;
  }
  if (f.city && it.city !== f.city) return false;
  if (f.pay) {
    const paid = m.kind === 'jobs' ? m.item.pay > 0 : !!m.item.funded;
    if (paid !== (f.pay === 'paid')) return false;
  }
  if (f.noExp) {
    if (m.kind === 'jobs') { if (!m.item.tags.includes('noexp')) return false; }
    else if ((m.item.req?.skills ?? []).length > 0) return false;
  }
  if (f.tags?.length) {
    if (m.kind === 'jobs') { if (!f.tags.every(t => m.item.tags.includes(t))) return false; }
    else if (f.tags.length !== 1 || f.tags[0] !== 'remote' || it.city !== 'remote') return false;
  }
  if (f.deadlineDays && f.deadlineDays > 0) {
    const left = daysUntil(it.deadline, today);
    if (left == null || left < 0 || left > f.deadlineDays) return false;
  }
  return queryMatches(s.query, [it.title.kk, it.title.ru, it.org.kk, it.org.ru, it.desc.kk, it.desc.ru]);
}

/** every item of the content that the saved search matches: newest first (posted_at), then by id */
export function savedResults(s: SavedSearch, content: { jobs: Job[]; opportunities: Opportunity[] }, today: string): Matchable[] {
  const all: Matchable[] = [
    ...content.opportunities.map(item => ({ kind: 'opportunities', item }) as Matchable),
    ...content.jobs.map(item => ({ kind: 'jobs', item }) as Matchable),
  ];
  return all.filter(m => matchesSaved(s, m, today))
    .sort((a, b) => (b.item.posted_at || '').localeCompare(a.item.posted_at || '') || a.item.id.localeCompare(b.item.id));
}

/** the saved search's filters as short labels (for its row); `tt` picks the language */
export function describe(s: Pick<SavedSearch, 'scope' | 'filters'>, tt: (kk: string, ru: string) => string): string[] {
  const out: string[] = [];
  if (s.scope === 'jobs') out.push(tt('Вакансиялар', 'Вакансии'));
  else if (s.scope === 'opps') out.push(tt('Мүмкіндіктер', 'Возможности'));
  const f = s.filters || {};
  if (f.pay === 'paid') out.push(tt('Ақылы', 'Оплачиваемые'));
  if (f.pay === 'unpaid') out.push(tt('Ақысыз', 'Без оплаты'));
  if (f.noExp) out.push(tt('Тәжірибесіз', 'Без опыта'));
  if (f.tags?.includes('evening')) out.push(tt('Кешке', 'По вечерам'));
  if (f.tags?.includes('remote')) out.push(tt('Қашықтан', 'Удалённо'));
  if (f.deadlineDays) out.push(tt(`Мерзімі ${f.deadlineDays} күн ішінде`, `Срок в течение ${f.deadlineDays} дн.`));
  return out;
}

/** the same search is already saved (the server refuses duplicates too) */
export function sameSearch(a: Pick<SavedSearch, 'query' | 'scope' | 'filters'>, b: Pick<SavedSearch, 'query' | 'scope' | 'filters'>): boolean {
  const norm = (f: SavedFilters) => JSON.stringify({ ...f, tags: f.tags ? [...f.tags].sort() : undefined }, Object.keys({ category: 1, city: 1, pay: 1, noExp: 1, deadlineDays: 1, tags: 1 }));
  return a.query === b.query && a.scope === b.scope && norm(a.filters || {}) === norm(b.filters || {});
}
