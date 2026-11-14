/* University / dean's office dashboard (FEATURE_DEANDASH, backend internal/deandash, docs/DEANDASH.md).
   The server sends aggregates only: a number about 1–4 students arrives as the string "< 5" and must never be
   turned back into a number here; shares come with the part, the whole and the rate already suppressed.
   Pure helpers tested in lib/deandash.test.ts. */
import { api } from '@/lib/account';
import type { Lang } from '@/lib/types';

/** an aggregate: a number, or HIDDEN when it is about fewer than 5 students */
export type Cell = number | '< 5';
export const HIDDEN = '< 5';
export interface Share { num: Cell; den: Cell; rate: number | null }
export interface Week { start: string; partial: boolean; active: Cell; planners: Cell; newStudents: Cell; groups: Cell; announcements: Cell; applications: Cell }
export interface BreakRow { key: string; students: Cell; active: Cell; planners: Cell }
export interface Dashboard {
  university: string; universities?: string[]; weeks: number; from: string; today: string; minGroup: number;
  students: Cell; weekly: Week[];
  engagement: { active: Share; planners: Share; newStudents: Cell; day1: Share; day7: Share; byFaculty: BreakRow[]; byCourse: BreakRow[] };
  groups: { total: Cell; created: Cell; withTimetable: Share; announcements: Cell; announcementsPerWeek: number | null; members: Share; verified: Share };
  docreq: { open: Cell; ready: Cell; collected: Cell; rejected: Cell; medianHoursToReady: number | null } | null;
  voice: {
    surveys: { id: number; title: string; status: string; responses: Share }[];
    responses: Share;
    feedback: { tickets: Cell; onTime: Share; overdue: Cell; medianHoursToReply: number | null; wellbeingRequests: Cell };
  };
  careers: { applications: Cell; applicants: Cell; responded14: Share; fairVisits: Cell; fairVisitors: Cell };
}

export const WEEK_CHOICES = [4, 8, 13, 26] as const;

function qs(university: string, weeks: number): string {
  const q = new URLSearchParams();
  if (university) q.set('university', university);
  q.set('weeks', String(weeks));
  return q.toString();
}

export const getDashboard = (university: string, weeks: number, lang: Lang) =>
  api<Dashboard>(`/api/console/university/dashboard?${qs(university, weeks)}`, { lang, cache: 'no-store' });

/** the CSV link (same aggregates, same scope checks) */
export const csvHref = (university: string, weeks: number) => `/api/console/university/dashboard.csv?${qs(university, weeks)}`;

/** a visible number, or null when the cell is suppressed */
export const num = (c: Cell | null | undefined): number | null => (typeof c === 'number' ? c : null);

/** a cell as text: "1 234", "< 5" */
export function fmtCell(c: Cell, locale = 'ru-RU'): string {
  return typeof c === 'number' ? c.toLocaleString(locale) : HIDDEN;
}

/** a share as text: "41.7%", "< 5" when suppressed, "—" when there is nobody to count */
export function fmtRate(s: Share): string {
  if (s.rate != null) return `${Number.isInteger(s.rate) ? s.rate : s.rate.toFixed(1)}%`;
  return s.den === 0 ? '—' : HIDDEN;
}

/** hours as "2.5 h"-style number text, or null (fewer than 5 cases) */
export const fmtHours = (h: number | null) => (h == null ? null : Number.isInteger(h) ? String(h) : h.toFixed(1));

/** bar heights 0–100 for a weekly series; a suppressed or zero week has height 0 and is drawn as a stub */
export function weekBars(weeks: Week[], pick: (w: Week) => Cell): { start: string; partial: boolean; cell: Cell; h: number }[] {
  const vals = weeks.map(w => num(pick(w)) ?? 0);
  const max = Math.max(0, ...vals);
  return weeks.map((w, i) => ({
    start: w.start, partial: w.partial, cell: pick(w),
    h: max > 0 && vals[i] > 0 ? Math.max(3, Math.round((vals[i] / max) * 100)) : 0,
  }));
}

/** the share of a breakdown row's students that planned (0–100), only when both numbers are visible */
export function rowShare(r: BreakRow, field: 'active' | 'planners' = 'planners'): number | null {
  const a = num(r[field]), s = num(r.students);
  return a != null && s != null && s > 0 ? Math.round((a / s) * 100) : null;
}

/** "2026-11-09" → "09.11" */
export const shortDay = (iso: string) => `${iso.slice(8, 10)}.${iso.slice(5, 7)}`;

/** the last complete week (the current one is partial), if any */
export function lastFull(weeks: Week[]): Week | null {
  for (let i = weeks.length - 1; i >= 0; i--) if (!weeks[i].partial) return weeks[i];
  return null;
}

/** the dashboard has no data at all yet (a new university): show the empty state instead of rows of zeros */
export function isEmpty(d: Dashboard): boolean {
  return d.students === 0 && num(d.groups.total) === 0 && d.voice.surveys.length === 0 && d.voice.feedback.tickets === 0 && d.careers.applications === 0;
}
