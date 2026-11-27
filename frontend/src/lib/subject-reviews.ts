/* «Пәндерге пікір» (FEATURE_SUBJECT_REVIEWS, backend internal/subjectreviews, docs/SUBJECT_REVIEWS.md): the API
   calls and the pure helpers (no DOM). Reviews are about the subject only: three 1–5 ratings, an optional tip that a
   moderator reads first, the term. Others see averages and tips only from 5 reviews, never an author. */
import { api } from '@/lib/account';
import { cleanSubjectName, nameKey, type SubjectNames } from '@/lib/platonus-view';
import type { Lang } from '@/lib/types';

export const TIP_MAX = 500;
export const REPORT_KIND = 'subject_review_tip';
export type Rating = 1 | 2 | 3 | 4 | 5;
export type TipStatus = 'none' | 'pending' | 'published' | 'rejected' | 'hidden';
export interface Averages { difficulty: number; usefulness: number; workload: number }
export interface Mine { term: string; difficulty: number; usefulness: number; workload: number; tip: string; tipStatus: TipStatus; tipReason: string | null; updatedAt: string }
export type Why = 'no_platonus' | 'not_taken' | 'consent_required' | 'unknown_subject';
export interface SubjectReviews {
  /** the count as a bucket: 5, 10, 20, 50, 100 «and more»; averages from the last snapshot (refreshed after 5 changes) */
  code: string; enough: boolean; min: number; countAtLeast?: number; avg?: Averages;
  /** id: the tip's random public key (for «Шағым»), not a review id */
  tips: { id: string; text: string }[]; canWrite: boolean; why?: Why; mine: Mine | null;
}
export interface Draft { term: string; difficulty: number; usefulness: number; workload: number; tip: string }
export interface Summary { items: Record<string, { countAtLeast: number; avg: Averages }>; min: number }

const q = (s: string) => encodeURIComponent(s);
export const getReviews = (p: { code?: string; name?: string }, lang: Lang, signal?: AbortSignal) =>
  api<SubjectReviews>(`/api/subject-reviews?${p.code ? 'code=' + q(p.code) : 'name=' + q(p.name || '')}`, { lang, cache: 'no-store', signal });
export const getSummary = (codes: string[], lang: Lang, signal?: AbortSignal) =>
  api<Summary>(`/api/subject-reviews/summary?${codes.slice(0, 40).map(c => 'code=' + q(c)).join('&')}`, { lang, signal });
export const saveReview = (code: string, d: Draft, lang: Lang) =>
  api<{ code: string; mine: Mine }>('/api/subject-reviews', { method: 'PUT', body: { code, ...d, tip: d.tip.trim() }, lang });
export const deleteReview = (code: string, lang: Lang) =>
  api<{ deleted: boolean }>(`/api/subject-reviews?code=${q(code)}`, { method: 'DELETE', lang });

/** the subject's Russian Platonus code from a name in any language (the names map of GET /api/me/platonus/data);
    '' when the map does not know it (the server then tries the shared names by `name`) */
export function codeFor(names: SubjectNames | null | undefined, name: string): string {
  if (!names || !name.trim()) return '';
  const clean = cleanSubjectName(name).name;
  const byName = names.byName?.[nameKey(name)] || names.byName?.[nameKey(clean)];
  if (byName) return byName;
  const key = nameKey(clean);
  for (const [code, v] of Object.entries(names.byCode ?? {})) {
    for (const s of [v.kk, v.ru, v.en, v.shortKk, v.shortRu, v.shortEn]) {
      if (s && nameKey(cleanSubjectName(s).name) === key) return code;
    }
  }
  return '';
}

/** the academic years offered for «when did you take it»: the current one (it starts in September) and 6 before */
export function termYears(now: Date): number[] {
  const start = now.getMonth() >= 8 ? now.getFullYear() : now.getFullYear() - 1;
  return Array.from({ length: 7 }, (_, i) => start - i);
}
export const TERMS = ['1', '2', '-1'] as const;
/** has the term begun? (term 1 in September of the start year, term 2 in January, the summer period in June after;
    the server refuses a term that has not) */
export function termStarted(year: number, term: string, now: Date): boolean {
  const start = term === '1' ? new Date(year, 8, 1) : term === '2' ? new Date(year + 1, 0, 1) : new Date(year + 1, 5, 1);
  return now.getTime() >= start.getTime();
}
export const parseTerm = (t: string): { year: number; term: string } | null => {
  const m = /^(20\d{2})-(1|2|-1|-2)$/.exec(t || '');
  return m ? { year: Number(m[1]), term: m[2] } : null;
};

export const emptyDraft = (now: Date): Draft => ({ term: `${termYears(now)[0]}-1`, difficulty: 0, usefulness: 0, workload: 0, tip: '' });
export const draftOf = (m: Mine | null, now: Date): Draft =>
  m ? { term: m.term, difficulty: m.difficulty, usefulness: m.usefulness, workload: m.workload, tip: m.tip } : emptyDraft(now);

/** what still blocks sending: the first missing rating, the term, a too long tip; null when ready */
export function draftProblem(d: Draft, now?: Date): 'ratings' | 'term' | 'tip_long' | null {
  if (![d.difficulty, d.usefulness, d.workload].every(v => Number.isInteger(v) && v >= 1 && v <= 5)) return 'ratings';
  const t = parseTerm(d.term);
  if (!t || (now && !termStarted(t.year, t.term, now))) return 'term';
  if (d.tip.trim().length > TIP_MAX) return 'tip_long';
  return null;
}

/** the same contact / ID-number check as the server (community.HasContact / HasLongNumber), shown while typing;
    the server is the authority and also refuses teacher names */
export function tipLooksPersonal(tip: string): boolean {
  if (/@[a-z0-9_]{4,}|t\.me\/|wa\.me\/|https?:\/\/|www\.|[a-z0-9._%+-]+@[a-z0-9.-]+\.[a-z]{2,}/i.test(tip)) return true;
  return /\d{6,}/.test(tip.replace(/[\s\-().]/g, ''));
}

/** an average for display: one decimal, «3,5» in kk/ru, «3.5» in en */
export const fmtAvg = (v: number, lang: Lang) => (Math.round(v * 10) / 10).toFixed(1).replace('.', lang === 'en' ? '.' : ',');
