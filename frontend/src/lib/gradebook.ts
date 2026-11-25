/* The Platonus gradebook for the «Бағалар» screen: pure shaping of GET /api/me/platonus/data → data.gradebook
   (lib/platonus-view.ts GradeSubject). Marks are Platonus' own text: «85», «н.п.» (class not held), «н» (absent), «»
   (still to come). Pure, no React; tested in gradebook.test.ts. */
import type { CalendarEvent, GradeGroup, GradeSubject } from '@/lib/platonus-view';

export const WEEKS = 15;
/** the weeks before and after the first boundary control (РК1 stands between them) */
export const FIRST_HALF = 7;

/** a plain Platonus number («90», «80.67», «88,5»); anything else is null */
export function mark(raw: string | undefined | null): number | null {
  const t = (raw ?? '').trim().replace(',', '.');
  if (!/^\d{1,3}(\.\d+)?$/.test(t)) return null;
  const n = Number(t);
  return n >= 0 && n <= 100 ? n : null;
}

/** the colour band of a score: ≥90 a, 75–89 b, 50–74 c, below 50 d */
export type Band = 'a' | 'b' | 'c' | 'd';
export const band = (v: number): Band => (v >= 90 ? 'a' : v >= 75 ? 'b' : v >= 50 ? 'c' : 'd');

export type CellKind = 'num' | 'np' | 'abs' | 'text' | 'empty';
export interface Cell { week: number; kind: CellKind; value: number | null; raw: string }

export function cellOf(week: number, raw: string | undefined): Cell {
  const t = (raw ?? '').trim();
  if (!t) return { week, kind: 'empty', value: null, raw: '' };
  const low = t.toLowerCase();
  if (low === 'н.п.' || low === 'н.п') return { week, kind: 'np', value: null, raw: t };
  if (low === 'н') return { week, kind: 'abs', value: null, raw: t };
  const v = mark(t);
  return v != null ? { week, kind: 'num', value: v, raw: t } : { week, kind: 'text', value: null, raw: t };
}

/** one week across the subject's groups (lecture, seminar, SRSP…): a number wins, then an absence, then «not held»,
    then other text; an empty cell only when every group is empty */
export function weekCell(groups: Pick<GradeGroup, 'weeks'>[], week: number): Cell {
  const cells = groups.map(g => cellOf(week, g.weeks[String(week)]));
  for (const kind of ['num', 'abs', 'np', 'text'] as const) {
    const hit = cells.find(c => c.kind === kind);
    if (hit) return hit;
  }
  return { week, kind: 'empty', value: null, raw: '' };
}
export const weekStrip = (groups: Pick<GradeGroup, 'weeks'>[]): Cell[] => Array.from({ length: WEEKS }, (_, i) => weekCell(groups, i + 1));

/** every «н» of every group (an absence at a lecture and at a seminar are two absences) */
export const absences = (groups: Pick<GradeGroup, 'weeks'>[]): number =>
  groups.reduce((n, g) => n + Object.values(g.weeks).filter(v => cellOf(0, v).kind === 'abs').length, 0);

export type Result =
  | { kind: 'final'; percent: number; letter: string }
  | { kind: 'rating'; label: 'Р1' | 'Р2'; value: number }
  | { kind: 'none' };

/** the big number of a card: the final result once the exam is in (a number for «Итоговый контроль», or a final % above
    zero), otherwise the latest rating (Р2, else Р1); «недоп.» and a 0 % «F» during the term are not a result yet */
export function currentResult(s: Pick<GradeSubject, 'finalControl' | 'finalPercent' | 'finalLetter' | 'r1' | 'r2'>): Result {
  const pct = mark(s.finalPercent);
  if (pct != null && (mark(s.finalControl) != null || pct > 0)) return { kind: 'final', percent: pct, letter: s.finalLetter.trim() };
  const r2 = mark(s.r2), r1 = mark(s.r1);
  if (r2 != null) return { kind: 'rating', label: 'Р2', value: r2 };
  if (r1 != null) return { kind: 'rating', label: 'Р1', value: r1 };
  return { kind: 'none' };
}
export const resultValue = (r: Result): number | null => (r.kind === 'final' ? r.percent : r.kind === 'rating' ? r.value : null);

/** the average of the subjects' current results, one decimal; null when none has one */
export function averageRating(subjects: GradeSubject[]): number | null {
  const vs = subjects.map(s => resultValue(currentResult(s))).filter((v): v is number => v != null);
  return vs.length ? Math.round((vs.reduce((a, b) => a + b, 0) / vs.length) * 10) / 10 : null;
}

export const totalAbsences = (subjects: GradeSubject[]): number => subjects.reduce((n, s) => n + absences(s.groups), 0);

/** the teacher line: distinct teachers, then the stream code of the first group («+2» for the others) */
export function teacherLine(s: Pick<GradeSubject, 'groups'>): { teacher: string; code: string } {
  const teachers = [...new Set(s.groups.map(g => g.teacher.trim()).filter(Boolean))];
  const codes = s.groups.map(g => g.code.trim()).filter(Boolean);
  const code = codes.length > 1 ? `${codes[0]} +${codes.length - 1}` : codes[0] ?? '';
  return { teacher: teachers.slice(0, 2).join(', ') + (teachers.length > 2 ? '…' : ''), code };
}

/** the next boundary control (РК) on or after `today` (YYYY-MM-DD) from the academic calendar */
export function nextBoundary(events: CalendarEvent[] | undefined, today: string): { number: number | null; start: string; end: string } | null {
  const hit = (events ?? [])
    .filter(e => e.kind === 'boundary' && e.start && (e.end ?? e.start) >= today)
    .sort((a, b) => (a.start! < b.start! ? -1 : 1))[0];
  return hit ? { number: hit.number ?? null, start: hit.start!, end: hit.end ?? hit.start! } : null;
}

/** the semester of the cached gradebook: «2026–2027», term 1/2, or an additional period (−1/−2) */
export function termParts(g: { year: number; term: number }): { years: string; term: number; additional: boolean } {
  return { years: `${g.year}–${g.year + 1}`, term: Math.abs(g.term), additional: g.term < 0 };
}
