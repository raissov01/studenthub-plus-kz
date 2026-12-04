/* The Platonus gradebook for the «Бағалар» screen: pure shaping of GET /api/me/platonus/data → data.gradebook
   (lib/platonus-view.ts GradeSubject). Marks are Platonus' own text: «85», «н.п.» («не предусмотрено»: no mark is provided for that week / group), «н» (absent), «»
   (still to come). Pure, no React; tested in gradebook.test.ts. */
import type { CalendarEvent, GradeGroup, GradeSubject } from '@/lib/platonus-view';
import { admission, EPS, fmtScore, GRADING, plScore, type Grading } from '@/lib/scores';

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
  /** the admission rating (Р1 + Р2) / 2 once both ratings are in (lib/gradebook.ts subjectView) */
  | { kind: 'admission'; value: number }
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
export const resultValue = (r: Result): number | null => (r.kind === 'final' ? r.percent : r.kind === 'rating' || r.kind === 'admission' ? r.value : null);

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

/* ---------- the exam column when it is text ---------- */
export type ExamText = 'pass' | 'fail' | 'not-admitted' | 'other';
/** Platonus' exam column when it holds a word, not a number: «зачет» / «зачтено» / «сынақ» a pass; «незачет», «не зачтено»,
    «неявка», «не явился» a fail; «недоп.» not admitted; anything else 'other'. The fail words are checked first («незачет»
    contains «зачет»), the pass words only at the start. A number or an empty cell → null. One rule for the phone card, the
    detail sheet and the laptop table. */
export function examText(raw: string | undefined | null): ExamText | null {
  const t = (raw ?? '').trim().toLocaleLowerCase('ru').replace(/ё/g, 'е');
  if (!t || mark(t) != null) return null;
  if (/недоп/.test(t)) return 'not-admitted';
  if (/^не\s*зач|незач|неявк|не\s*явил|\bfail|өтпеді|келмеді/.test(t)) return 'fail';
  if (/^(зач|сынақ|pass)/.test(t)) return 'pass';
  return 'other';
}
/** the exam cell is flagged (red) unless it is a number or a pass word */
export const examBad = (raw: string | undefined | null): boolean => { const k = examText(raw); return k != null && k !== 'pass'; };

/* ---------- «how am I doing» for a phone card and the detail sheet ---------- */
export type Status = 'good' | 'edge' | 'risk' | 'passed';
export type StatusWhy =
  | 'final-pass' | 'final-fail' | 'exam-below' | 'exam-fail' | 'not-admitted'
  | 'adm-ok' | 'adm-below'
  | 'one-ok' | 'one-below' | 'one-unreachable';
/** what a card and its sheet say about a subject: the big number, a status and the numbers its sentence names */
export interface SubjectView {
  /** the big number: the final, else the admission rating once both ratings are in, else the latest rating */
  result: Result;
  status: Status | null;
  why: StatusWhy | null;
  /** the admission rating as shown (one decimal): Platonus' own «Рейтинг допуска», else (Р1 + Р2) / 2; null until both are in */
  admission: number | null;
  /** with one rating in: the other rating that makes the admission rating reach GRADING.minAdmission (one decimal, rounded up) */
  need: number | null;
  /** the rating still to come («Р2» when only Р1 is in) */
  other: 'Р1' | 'Р2' | null;
  /** the exam column when it is a word */
  exam: ExamText | null;
}
type ViewPick = Pick<GradeSubject, 'finalControl' | 'finalPercent' | 'finalLetter' | 'r1' | 'r2' | 'rk1' | 'rk2' | 'admission'>;
const shownScore = (v: number) => Number(fmtScore(v));
const below = (v: number, min: number) => v < min - EPS;

/** One function for the phone card and the detail sheet, by lib/scores.ts rules only (GRADING thresholds, admission(),
    EPS), never contradicting each other:
    - a fail word in the exam column («незачет», «неявка») → risk;
    - the final is in: exam below GRADING.minExam (scores.ts exam_failed), final below minFinal or «F» → risk; otherwise
      «Өтті» (passed), whatever the letter;
    - «недоп.» → risk;
    - both ratings in: the admission rating (Platonus' own, else admission() of Р1/Р2), compared as shown (one decimal):
      below minAdmission risk, below 75 at the edge, else good;
    - one rating in: the same bands on it, and the other rating needed for admission (computed with admission()). */
export function subjectView(s: ViewPick, g: Grading = GRADING): SubjectView {
  const exam = examText(s.finalControl);
  const cur = currentResult(s);
  const e = { rk1: plScore(s.r1) ?? plScore(s.rk1), rk2: plScore(s.r2) ?? plScore(s.rk2) };
  const both = e.rk1 != null && e.rk2 != null;
  const adm = both ? plScore(s.admission) ?? shownScore(admission(e, g)!) : null;
  const base = { admission: adm, need: null, other: null, exam } as const;
  const result: Result = cur.kind !== 'final' && adm != null ? { kind: 'admission', value: adm } : cur;
  const v = (status: Status, why: StatusWhy, extra: Partial<SubjectView> = {}): SubjectView => ({ ...base, result, status, why, ...extra });
  if (exam === 'fail') return v('risk', 'exam-fail');
  if (cur.kind === 'final') {
    const x = mark(s.finalControl);
    if (x != null && below(x, g.minExam)) return v('risk', 'exam-below');
    if (below(cur.percent, g.minFinal) || cur.letter.toUpperCase() === 'F') return v('risk', 'final-fail');
    return v('passed', 'final-pass');
  }
  if (exam === 'not-admitted') return v('risk', 'not-admitted');
  if (adm != null) return below(adm, g.minAdmission) ? v('risk', 'adm-below') : v(below(adm, 75) ? 'edge' : 'good', 'adm-ok');
  if (cur.kind === 'rating') {
    const one = shownScore(cur.value);
    const mine = cur.label === 'Р1' ? g.rk1 : g.rk2, theirs = cur.label === 'Р1' ? g.rk2 : g.rk1;
    let need = Math.max(0, Math.ceil(((g.minAdmission - one * mine) / theirs) * 10 - EPS) / 10);
    const withNeed = (n: number) => admission(cur.label === 'Р1' ? { rk1: one, rk2: n } : { rk1: n, rk2: one }, g)!;
    if (below(withNeed(need), g.minAdmission)) need = Math.round((need + 0.1) * 10) / 10; // float guard: admission() decides
    const other = cur.label === 'Р1' ? 'Р2' : 'Р1';
    if (need > 100 + EPS) return v('risk', 'one-unreachable', { other });
    if (below(one, g.minAdmission)) return v('risk', 'one-below', { need, other });
    return v(below(one, 75) ? 'edge' : 'good', 'one-ok', { need, other });
  }
  return { ...base, result, status: null, why: null };
}

/** the status alone (subjectView without the numbers); no result yet → null */
export function subjectStatus(s: ViewPick, g: Grading = GRADING): { status: Status; why: StatusWhy } | null {
  const v = subjectView(s, g);
  return v.status && v.why ? { status: v.status, why: v.why } : null;
}
