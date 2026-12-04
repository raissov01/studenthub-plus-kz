/* The Platonus gradebook for the «Бағалар» screen: pure shaping of GET /api/me/platonus/data → data.gradebook
   (lib/platonus-view.ts GradeSubject). Marks are Platonus' own text: «85», «н.п.» («не предусмотрено»: no mark is provided for that week / group), «н» (absent), «»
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

/** one week across the subject's groups (lecture, seminar, SRSP…): a number wins, then an absence, then «н.п.» (not provided),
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

/* ---------- groups of a subject: lecture, practice, lab, СРСП ---------- */
export type GroupKind = 'lecture' | 'practice' | 'lab' | 'srsp' | 'other';
const KIND_OF: Record<string, GroupKind> = {
  l: 'lecture', lec: 'lecture', lect: 'lecture',
  p: 'practice', pr: 'practice', prac: 'practice', s: 'practice', sem: 'practice',
  lab: 'lab', lb: 'lab',
  srsp: 'srsp', срсп: 'srsp', srs: 'srsp',
};
/** the type of a group from its code's last segment («PYaP 112252-35-Lab» → lab); an unknown suffix is kept raw */
export function groupKind(code: string): { kind: GroupKind; suffix: string } {
  const suffix = (code.trim().split(/[-\s]+/).pop() ?? '').trim();
  const kind = KIND_OF[suffix.toLowerCase()];
  return kind ? { kind, suffix } : { kind: 'other', suffix: /^\d+$/.test(suffix) ? '' : suffix };
}
const KIND_ORDER: GroupKind[] = ['lecture', 'practice', 'lab', 'srsp', 'other'];
/** lecture first, then practice, lab, СРСП, the rest; the order Platonus gave is kept inside a type */
export function sortedGroups<G extends { code: string }>(groups: G[]): G[] {
  return groups.map((g, i) => ({ g, i, o: KIND_ORDER.indexOf(groupKind(g.code).kind) })).sort((a, b) => a.o - b.o || a.i - b.i).map(x => x.g);
}
/** the «н» marks of one group */
export const groupAbsences = (g: Pick<GradeGroup, 'weeks'>): number => absences([g]);
/** the teacher to print beside a group: only when it differs from the subject's first teacher */
export function groupTeacher(groups: { teacher: string }[], g: { teacher: string }): string {
  const lead = groups[0]?.teacher.trim() ?? '';
  const t = g.teacher.trim();
  return t && t !== lead ? t : '';
}

/* ---------- «how am I doing» for a phone card ---------- */
export type Status = 'good' | 'edge' | 'risk';
export type StatusWhy = 'final-pass' | 'final-fail' | 'not-admitted' | 'below-admission' | 'near-admission' | 'on-track';
/** a plain-language status of a subject from its current result, by the existing thresholds only: the colour bands above
    (≥75 good, 50–74 at the edge, below 50 at risk; 50 is GRADING.minAdmission / minFinal) and Platonus' own «недоп.»
    (not admitted) in the exam column. No result yet → null. */
export function subjectStatus(s: Pick<GradeSubject, 'finalControl' | 'finalPercent' | 'finalLetter' | 'r1' | 'r2'>, minPass = 50): { status: Status; why: StatusWhy } | null {
  const r = currentResult(s);
  if (r.kind === 'final') {
    if (r.percent < minPass || r.letter.toUpperCase() === 'F') return { status: 'risk', why: 'final-fail' };
    return { status: band(r.percent) === 'c' ? 'edge' : 'good', why: 'final-pass' };
  }
  if (/недоп/i.test(s.finalControl)) return { status: 'risk', why: 'not-admitted' };
  if (r.kind === 'none') return null;
  if (r.value < minPass) return { status: 'risk', why: 'below-admission' };
  return band(r.value) === 'c' ? { status: 'edge', why: 'near-admission' } : { status: 'good', why: 'on-track' };
}
